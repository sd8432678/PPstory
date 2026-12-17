extends Node
## HTTP 协议客户端（服务端 docs/api.md v1）
##
## 统一信封：{code, msg, data, server_time}，code == 0 为成功。
## 字段解析全部交给 Protocol，本文件只负责 HTTP、token、幂等键与错误归一化。
## 未在 v1 文档中的解锁接口先按假设实现（见 unlock_plot），待服务端确认。

signal unauthorized
## 登录态失效（code 1002 / HTTP 401）：UI 应回到登录页

const SETTING_BASE_URL := "ppstory/network/api_base_url"
const SETTING_TIMEOUT := "ppstory/network/request_timeout"
const DEFAULT_BASE_URL := "http://127.0.0.1:8080"
const ENV_BASE_URL := "PPSTORY_API_BASE_URL"
const DEVICE_ID_PATH := "user://device_id"

const PATH_GUEST := "/api/v1/auth/guest"
const PATH_LOGOUT := "/api/v1/auth/logout"
const PATH_FARM := "/api/v1/farm"
const PATH_ORDERS := "/api/v1/orders"
const PATH_CATALOG := "/api/v1/catalog"

var base_url: String = DEFAULT_BASE_URL
var request_timeout: float = 10.0
var token: String = ""
var player: Dictionary = {}
var server_time_offset: int = 0
var device_id: String = ""

func _ready() -> void:
	base_url = str(ProjectSettings.get_setting(SETTING_BASE_URL, DEFAULT_BASE_URL)).strip_edges()
	request_timeout = float(ProjectSettings.get_setting(SETTING_TIMEOUT, 10.0))
	server_time_offset = int(ProjectSettings.get_setting("ppstory/network/server_time_offset", 0))

	# 环境变量覆盖（联调/CI 用，不改工程配置）
	var env_url := OS.get_environment(ENV_BASE_URL).strip_edges()
	if env_url != "":
		base_url = env_url
	base_url = base_url.trim_suffix("/")
	device_id = _load_device_id()

func set_base_url(url: String) -> void:
	base_url = url.strip_edges().trim_suffix("/")

func is_logged_in() -> bool:
	return token != ""

# ---------------------------------------------------------------- 协议方法

## 游客登录 / 注册（v1：设备号即账号）
func guest_login(nickname: String = "") -> Dictionary:
	var body := {"device_id": device_id}
	body["nickname"] = nickname if nickname != "" else "农夫" + device_id.substr(maxi(device_id.length() - 4, 0))
	var result: Dictionary = await _request(HTTPClient.METHOD_POST, PATH_GUEST, body)
	if bool(result.get("ok", false)):
		var data: Dictionary = result.get("data", {})
		token = str(data.get("token", ""))
		var farm_data: Dictionary = data.get("farm", {}) if typeof(data.get("farm", {})) == TYPE_DICTIONARY else {}
		player = Protocol.player(farm_data)
		if token == "":
			return _error(0, "登录响应缺少 token")
	return result

func logout() -> void:
	if token != "":
		await _request(HTTPClient.METHOD_POST, PATH_LOGOUT)
	token = ""
	player = {}

func fetch_farm() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_FARM)

## 拜访他人农场
func fetch_farm_of(account_id: String) -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, "/api/v1/farms/" + account_id.uri_encode())

func plant(index: int, crop_id: String) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, "/api/v1/farm/plots/%d/plant" % index, {"crop_id": crop_id})

func harvest(index: int) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, "/api/v1/farm/plots/%d/harvest" % index)

## ASSUMED：v1 文档暂无解锁接口，先按此约定实现；服务端确定后只改本方法
func unlock_plot(index: int) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, "/api/v1/farm/plots/%d/unlock" % index)

func fetch_orders() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_ORDERS)

func complete_order(order_id: String) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, "/api/v1/orders/" + order_id.uri_encode() + "/complete")

func steal(account_id: String, plot_index: int) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, "/api/v1/farms/" + account_id.uri_encode() + "/steal", {
		"plot_index": plot_index,
	})

func fetch_catalog() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_CATALOG)

# ---------------------------------------------------------------- 内部实现

func _request(method: int, path: String, body: Variant = null) -> Dictionary:
	if base_url == "":
		return _error(0, "未配置服务端地址")

	var http := HTTPRequest.new()
	http.timeout = request_timeout
	add_child(http)

	var headers := PackedStringArray(["Content-Type: application/json; charset=utf-8", "Accept: application/json"])
	if token != "":
		headers.append("Authorization: Bearer " + token)
	if method != HTTPClient.METHOD_GET:
		headers.append("Idempotency-Key: " + _make_idempotency_key())

	var payload := "" if body == null else JSON.stringify(body)
	var start_error := http.request(base_url + path, headers, method, payload)
	if start_error != OK:
		http.queue_free()
		return _error(0, "无法发起请求（%s）" % error_string(start_error))

	var completed: Array = await http.request_completed
	http.queue_free()

	var result_code: int = completed[0]
	var status: int = completed[1]
	var raw_body: PackedByteArray = completed[3]

	if result_code != HTTPRequest.RESULT_SUCCESS:
		return _error(0, "网络请求失败（%s）" % _result_string(result_code))

	var envelope := Protocol.envelope(raw_body.get_string_from_utf8())
	var code: int = envelope.get("code", -1)
	if status == 401 or code == 1002:
		token = ""
		player = {}
		unauthorized.emit()
		return _error(1002, Protocol.error_text(1002))
	if not bool(envelope.get("ok", false)):
		return _error(code, Protocol.error_text(code, str(envelope.get("msg", ""))))

	var server_time: int = envelope.get("server_time", 0)
	if server_time > 0:
		server_time_offset = server_time - int(Time.get_unix_time_from_system() * 1000.0)

	envelope["data"] = envelope.get("data", {})
	return envelope

func _error(code: int, message: String) -> Dictionary:
	return {"ok": false, "code": code, "msg": message, "message": message, "data": {}, "server_time": 0}

func _result_string(result_code: int) -> String:
	match result_code:
		HTTPRequest.RESULT_CANT_CONNECT:
			return "无法连接服务器"
		HTTPRequest.RESULT_CANT_RESOLVE:
			return "域名解析失败"
		HTTPRequest.RESULT_CONNECTION_ERROR:
			return "连接错误"
		HTTPRequest.RESULT_TLS_HANDSHAKE_ERROR:
			return "TLS 握手失败"
		HTTPRequest.RESULT_TIMEOUT:
			return "请求超时"
		_:
			return "结果码 %d" % result_code

func _make_idempotency_key() -> String:
	return "%d-%d-%d" % [int(Time.get_unix_time_from_system() * 1000.0), Time.get_ticks_usec(), randi() % 100000]

## 设备号存 user://，首次启动生成 UUID（v1 游客登录用）
func _load_device_id() -> String:
	var config := ConfigFile.new()
	if config.load(DEVICE_ID_PATH) == OK:
		var saved := str(config.get_value("device", "id", ""))
		if saved != "":
			return saved
	var generated := _generate_uuid()
	config.set_value("device", "id", generated)
	config.save(DEVICE_ID_PATH)
	return generated

func _generate_uuid() -> String:
	var bytes := PackedByteArray()
	bytes.resize(16)
	for i in 16:
		bytes[i] = randi() % 256
	return "%s-%s-%s-%s-%s" % [
		bytes.slice(0, 4).hex_encode(),
		bytes.slice(4, 6).hex_encode(),
		bytes.slice(6, 8).hex_encode(),
		bytes.slice(8, 10).hex_encode(),
		bytes.slice(10, 16).hex_encode(),
	]
