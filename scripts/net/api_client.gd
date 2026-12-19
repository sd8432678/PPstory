extends Node
## HTTP 协议客户端（服务端 docs/api.md v1）
##
## 统一信封：{code, msg, data, server_time}，code == 0 为成功。
## 字段解析全部交给 Protocol，本文件只负责 HTTP、token、幂等键与错误归一化。
## 网络层失败（非业务码）与 HTTP 5xx 会用同一个 Idempotency-Key 自动重试。

signal unauthorized
## 登录态失效（code 1002 / HTTP 401）：UI 应回到登录页

const SETTING_BASE_URL := "ppstory/network/api_base_url"
const SETTING_TIMEOUT := "ppstory/network/request_timeout"
const DEFAULT_BASE_URL := "http://127.0.0.1:8080"
const ENV_BASE_URL := "PPSTORY_API_BASE_URL"
const DEVICE_ID_PATH := "user://device_id"
## 单次逻辑请求最多尝试次数（含首次），重试用同一幂等键
const MAX_ATTEMPTS := 3
## 重试间隔（秒）
const RETRY_DELAYS := [0.5, 1.5]

const PATH_GUEST := "/api/v1/auth/guest"
const PATH_LOGOUT := "/api/v1/auth/logout"
const PATH_FARM := "/api/v1/farm"
const PATH_ORDERS := "/api/v1/orders"
const PATH_CATALOG := "/api/v1/catalog"
const PATH_SEED_SHOP := "/api/v1/shop/seeds"
const PATH_SEED_BUY := "/api/v1/shop/seeds/buy"
const PATH_NEWBIE := "/api/v1/newbie"
const PATH_INVENTORY := "/api/v1/inventory"
const PATH_SELL := "/api/v1/warehouse/sell"
const PATH_PLAYERS := "/api/v1/players"
const PATH_AID_RECORDS := "/api/v1/farms/me/aid-records"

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

## 服务端当前时间（毫秒），用于倒计时；由每个响应的 server_time 校准
func server_now_ms() -> int:
	return int(Time.get_unix_time_from_system() * 1000.0) + server_time_offset

## 用任意带 server_time 的响应/帧校准本地偏差（HTTP 与 WS 共用）
func apply_server_time(server_time_ms: int) -> void:
	if server_time_ms > 0:
		server_time_offset = server_time_ms - int(Time.get_unix_time_from_system() * 1000.0)

## WebSocket 地址：http(s) -> ws(s)，token 走 query（Godot 握手头不便）
func ws_url() -> String:
	var url := base_url
	if url.begins_with("https://"):
		url = "wss://" + url.substr(8)
	elif url.begins_with("http://"):
		url = "ws://" + url.substr(7)
	return url + "/ws?token=" + token.uri_encode()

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

## 真实服务端已提供该接口（docs/api.md 4.5），无需再假设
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

## 一键偷菜（stage3a）：单次批量请求，返回 results[] + summary + steal_attempts
func steal_batch(account_id: String) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, "/api/v1/farms/" + account_id.uri_encode() + "/steal/batch", {})

## 串门照顾（stage3a）：kind = water / pest / all；一次处理全部待处理地块
func care(account_id: String, kind: String) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, "/api/v1/farms/" + account_id.uri_encode() + "/care", {
		"kind": kind,
	})

func fetch_catalog() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_CATALOG)

## 种子商店（0.4.3）：服务端按等级过滤，返回 price / owned
func fetch_seed_shop() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_SEED_SHOP)

## 购买种子：{crop_id, qty}，写请求自动带幂等键
func buy_seeds(crop_id: String, qty: int) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, PATH_SEED_BUY, {"crop_id": crop_id, "qty": qty})

## 新手链进度（只读，客户端不负责上报完成）
func fetch_newbie() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_NEWBIE)

## 仓库列表
func fetch_inventory() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_INVENTORY)

## 出售仓库产物：{item_id, qty}，单价与总额由服务端计算
func sell_item(item_id: String, qty: int) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, PATH_SELL, {"item_id": item_id, "qty": qty})

## 邻居列表（服务端临时实现，供推荐列表使用）
func fetch_players() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_PLAYERS)

## 阶段 2 C6：我的农场被帮收/帮浇记录（服务端未上线时返回失败，调用方按空态处理）
func fetch_aid_records(limit: int = 20) -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, "%s?limit=%d" % [PATH_AID_RECORDS, clampi(limit, 1, 100)])

## 阶段 2 门面复用入口：与阶段 1 共用 base_url / token / 幂等键 / 重试 / 信封归一化
func api_request(method: int, path: String, body: Variant = null) -> Dictionary:
	return await _request(method, path, body)

# ---------------------------------------------------------------- 内部实现

## 单次逻辑请求：网络失败/5xx 用同一幂等键重试，业务失败直接返回
func _request(method: int, path: String, body: Variant = null) -> Dictionary:
	if base_url == "":
		return _error(0, "未配置服务端地址")

	# 幂等键在重试期间保持不变，服务端才能识别为重放
	var idem_key := _make_idempotency_key() if method != HTTPClient.METHOD_GET else ""
	var last: Dictionary = {}
	for attempt in MAX_ATTEMPTS:
		last = await _attempt(method, path, body, idem_key)
		if not bool(last.get("retryable", false)):
			break
		if attempt >= MAX_ATTEMPTS - 1:
			last["msg"] = "%s（已重试 %d 次）" % [str(last.get("msg", "")), attempt]
			last["message"] = last["msg"]
			break
		var delay: float = RETRY_DELAYS[mini(attempt, RETRY_DELAYS.size() - 1)]
		push_warning("请求失败，%.1fs 后重试：%s %s（%s）" % [delay, method, path, str(last.get("msg", ""))])
		await get_tree().create_timer(delay).timeout
	last.erase("retryable")
	if last.is_empty():
		return _error(0, "请求未完成")
	return last

## 真正发一次 HTTP，返回带 retryable 标记的归一化结果
func _attempt(method: int, path: String, body: Variant, idem_key: String) -> Dictionary:
	var http := HTTPRequest.new()
	http.timeout = request_timeout
	add_child(http)

	var headers := PackedStringArray(["Content-Type: application/json; charset=utf-8", "Accept: application/json"])
	if token != "":
		headers.append("Authorization: Bearer " + token)
	if idem_key != "":
		headers.append("Idempotency-Key: " + idem_key)

	var payload := "" if body == null else JSON.stringify(body)
	var start_error := http.request(base_url + path, headers, method, payload)
	if start_error != OK:
		http.queue_free()
		var start_failure := _error(0, "无法发起请求（%s）" % error_string(start_error))
		start_failure["retryable"] = true
		return start_failure

	var completed: Array = await http.request_completed
	http.queue_free()

	var result_code: int = completed[0]
	var status: int = completed[1]
	var raw_body: PackedByteArray = completed[3]

	if result_code != HTTPRequest.RESULT_SUCCESS:
		var network_failure := _error(0, "网络请求失败（%s）" % _result_string(result_code))
		network_failure["retryable"] = true
		return network_failure

	if status == 404:
		# 路径不存在（如服务端尚未开放阶段 2 接口）：不重试，给出明确提示
		return _error(-1, "服务端接口暂不可用（HTTP 404）")

	var envelope := Protocol.envelope(raw_body.get_string_from_utf8())
	var code: int = envelope.get("code", -1)
	if status == 401 or code == 1002:
		token = ""
		player = {}
		unauthorized.emit()
		return _error(1002, Protocol.error_text(1002))
	if not bool(envelope.get("ok", false)):
		var business_failure := _error(code, Protocol.error_text(code, str(envelope.get("msg", ""))))
		# 5xx / 1500 服务端未缓存幂等结果，允许同键重试
		business_failure["retryable"] = status >= 500
		return business_failure

	var server_time: int = envelope.get("server_time", 0)
	if server_time > 0:
		apply_server_time(server_time)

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
