extends Node
## HTTP 协议客户端（阶段 1）
##
## ⚠ 协议状态：服务端接口文档尚未同步到客户端，本文件按“阶段 1 假设契约”实现，
##   所有端点、请求体与响应字段映射都集中在这里；与服务端对齐后只改本文件，场景/UI 不受影响。
##
## 统一响应信封假设：
##   { "code": 0, "message": "", "data": { ... } }   code == 0 视为成功
## 认证假设：登录返回 token，后续请求带 Authorization: Bearer <token>
##
## 端点（假设）：
##   POST /api/auth/login            {username, password}        -> {token, player}
##   GET  /api/farm[?player_id=]                                 -> {player, width, height, plots[]}
##   POST /api/farm/plant            {x, y, crop_id}             -> {farm}
##   POST /api/farm/harvest          {x, y}                      -> {farm, reward}
##   GET  /api/orders                                            -> {orders[]}
##   POST /api/orders/{id}/submit                                -> {order, reward}
##   POST /api/farm/steal            {player_id, x, y}           -> {farm, reward}

signal unauthorized
## 登录态失效（401）：UI 应回到登录页

const SETTING_BASE_URL := "ppstory/network/api_base_url"
const SETTING_TIMEOUT := "ppstory/network/request_timeout"
const DEFAULT_BASE_URL := "http://127.0.0.1:8080"
const ENV_BASE_URL := "PPSTORY_API_BASE_URL"

const PATH_LOGIN := "/api/auth/login"
const PATH_FARM := "/api/farm"
const PATH_PLANT := "/api/farm/plant"
const PATH_HARVEST := "/api/farm/harvest"
const PATH_ORDERS := "/api/orders"
const PATH_STEAL := "/api/farm/steal"

## 服务端地址，可在 project.godot 的 ppstory/network/api_base_url 配置，
## 也可用环境变量 PPSTORY_API_BASE_URL 覆盖，或在登录页里直接填写。
var base_url: String = DEFAULT_BASE_URL
var request_timeout: float = 10.0
var token: String = ""
var player: Dictionary = {}

func _ready() -> void:
	base_url = str(ProjectSettings.get_setting(SETTING_BASE_URL, DEFAULT_BASE_URL)).strip_edges()
	request_timeout = float(ProjectSettings.get_setting(SETTING_TIMEOUT, 10.0))
	var env_url := OS.get_environment(ENV_BASE_URL).strip_edges()
	if env_url != "":
		base_url = env_url
	base_url = base_url.trim_suffix("/")

func set_base_url(url: String) -> void:
	base_url = url.strip_edges().trim_suffix("/")

func is_logged_in() -> bool:
	return token != ""

func logout() -> void:
	token = ""
	player = {}

# ---------------------------------------------------------------- 协议方法

func login(username: String, password: String) -> Dictionary:
	var result: Dictionary = await _request(HTTPClient.METHOD_POST, PATH_LOGIN, {
		"username": username,
		"password": password,
	})
	if bool(result.get("ok", false)):
		var data: Dictionary = result.get("data", {})
		token = str(data.get("token", ""))
		var player_data: Variant = data.get("player", {})
		player = player_data if typeof(player_data) == TYPE_DICTIONARY else {}
		if token == "":
			return _error(0, "登录响应缺少 token")
	return result

## 查询农场；target_player_id 非空时查询其他玩家（用于偷菜）
func fetch_farm(target_player_id: String = "") -> Dictionary:
	var path := PATH_FARM
	if target_player_id != "":
		path += "?player_id=" + target_player_id.uri_encode()
	return await _request(HTTPClient.METHOD_GET, path)

func plant(x: int, y: int, crop_id: String) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, PATH_PLANT, {
		"x": x,
		"y": y,
		"crop_id": crop_id,
	})

func harvest(x: int, y: int) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, PATH_HARVEST, {
		"x": x,
		"y": y,
	})

func fetch_orders() -> Dictionary:
	return await _request(HTTPClient.METHOD_GET, PATH_ORDERS)

func submit_order(order_id: String) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, PATH_ORDERS + "/" + order_id.uri_encode() + "/submit")

func steal(target_player_id: String, x: int, y: int) -> Dictionary:
	return await _request(HTTPClient.METHOD_POST, PATH_STEAL, {
		"player_id": target_player_id,
		"x": x,
		"y": y,
	})

# ---------------------------------------------------------------- 内部实现

func _request(method: int, path: String, body: Variant = null) -> Dictionary:
	if base_url == "":
		return _error(0, "未配置服务端地址")

	var http := HTTPRequest.new()
	http.timeout = request_timeout
	add_child(http)

	var headers := PackedStringArray(["Content-Type: application/json", "Accept: application/json"])
	if token != "":
		headers.append("Authorization: Bearer " + token)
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
	if status == 401:
		logout()
		unauthorized.emit()
		return _error(status, "登录状态已失效，请重新登录")

	var json := JSON.new()
	if json.parse(raw_body.get_string_from_utf8()) != OK or typeof(json.data) != TYPE_DICTIONARY:
		return _error(status, "响应格式异常（HTTP %d）" % status)

	var response: Dictionary = json.data
	var code := int(response.get("code", 0))
	var message := str(response.get("message", ""))
	if status >= 400 or code != 0:
		if message == "":
			message = "请求失败（HTTP %d）" % status
		return _error(code if code != 0 else status, message)

	var data: Variant = response.get("data", {})
	return {
		"ok": true,
		"code": 0,
		"message": message,
		"data": data if typeof(data) == TYPE_DICTIONARY else {},
	}

func _error(code: int, message: String) -> Dictionary:
	return {"ok": false, "code": code, "message": message, "data": {}}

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
