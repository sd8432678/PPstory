extends Node
## WebSocket 推送客户端（docs/api.md 第 5 节）
##
## 只做“服务端状态已变化”的通知，所有写操作仍走 HTTP；收到事件后由场景拉全量快照校准。
## 断线后指数退避重连（1/2/4…上限 30s），重连成功发出 connected(true) 供场景全量刷新。

signal connected(reconnected: bool)
signal disconnected
signal ws_event(type: String, data: Dictionary)

const CONNECT_TIMEOUT := 8.0
const PING_INTERVAL := 20.0
## 超过该时长没有收到 pong 视为假死，主动断开重连（服务端 60s 无 pong 会踢）
const PONG_TIMEOUT := 50.0
const MAX_BACKOFF := 30.0
const ENV_WS_URL := "PPSTORY_WS_URL"

enum State { IDLE, CONNECTING, OPEN, WAITING_RECONNECT }

var _socket := WebSocketPeer.new()
var _state: State = State.IDLE
var _url: String = ""
var _backoff: float = 1.0
var _wait_left: float = 0.0
var _connect_left: float = 0.0
var _ping_left: float = 0.0
var _last_pong_ms: int = 0
var _had_session: bool = false
var _req_seq: int = 0

var account_id: String = ""
var events_received: int = 0
var reconnect_count: int = 0
var last_event_type: String = ""

func _ready() -> void:
	process_mode = Node.PROCESS_MODE_ALWAYS

## 登录成功后调用：地址由 Net 根据当前 base_url + token 生成
func connect_ws() -> void:
	_url = _resolve_url()
	_backoff = 1.0
	_had_session = false
	_open()

## 优先用环境变量覆盖（联调/代理），否则按当前 Net 的 base_url + token 生成
func _resolve_url() -> String:
	var env_url := OS.get_environment(ENV_WS_URL).strip_edges()
	if env_url != "":
		return env_url
	if Net.token == "":
		return ""
	return Net.ws_url()

func disconnect_ws() -> void:
	_url = ""
	_state = State.IDLE
	if _socket.get_ready_state() != WebSocketPeer.STATE_CLOSED:
		_socket.close(1000, "client logout")

func is_open() -> bool:
	return _state == State.OPEN

func status_text() -> String:
	match _state:
		State.OPEN:
			return "WS 已连接"
		State.CONNECTING:
			return "WS 连接中…"
		State.WAITING_RECONNECT:
			return "WS 重连中（%d）" % int(ceilf(_wait_left))
		_:
			return "WS 未连接"

func _process(delta: float) -> void:
	if _state == State.IDLE:
		return
	if _state == State.WAITING_RECONNECT:
		_wait_left -= delta
		if _wait_left <= 0.0:
			_open()
		return

	_socket.poll()
	var ready_state := _socket.get_ready_state()
	match ready_state:
		WebSocketPeer.STATE_OPEN:
			if _state == State.CONNECTING:
				_on_open()
			_drain_packets()
			_ping_left -= delta
			if _ping_left <= 0.0:
				_send_ping()
			if _last_pong_ms > 0 and now_ms() - _last_pong_ms > int(PONG_TIMEOUT * 1000.0):
				push_warning("WebSocket 心跳超时，主动重连")
				_close_and_retry()
		WebSocketPeer.STATE_CLOSING:
			pass
		WebSocketPeer.STATE_CLOSED:
			if _state == State.CONNECTING:
				_connect_left -= delta
				if _connect_left <= 0.0:
					_schedule_reconnect("连接超时")
			else:
				_schedule_reconnect("连接已关闭")
		_:
			_connect_left -= delta
			if _connect_left <= 0.0:
				_schedule_reconnect("连接超时")

func _open() -> void:
	# token 可能已刷新（重新登录），每次连接都按当前登录态重算地址
	_url = _resolve_url()
	if _url == "":
		_state = State.IDLE
		return
	if _socket.get_ready_state() != WebSocketPeer.STATE_CLOSED:
		_socket.close(1000, "reconnect")
	_socket = WebSocketPeer.new()
	var error := _socket.connect_to_url(_url)
	if error != OK:
		push_warning("WebSocket 发起连接失败：%s" % error_string(error))
		_state = State.CONNECTING
		_schedule_reconnect("发起连接失败")
		return
	_state = State.CONNECTING
	_connect_left = CONNECT_TIMEOUT
	_ping_left = PING_INTERVAL
	_last_pong_ms = 0

func _on_open() -> void:
	_state = State.OPEN
	_backoff = 1.0
	_ping_left = PING_INTERVAL
	_last_pong_ms = now_ms()
	var is_reconnect := _had_session
	_had_session = true
	if is_reconnect:
		reconnect_count += 1
	connected.emit(is_reconnect)

func _drain_packets() -> void:
	while _socket.get_available_packet_count() > 0:
		var packet := _socket.get_packet()
		var text := packet.get_string_from_utf8()
		var json := JSON.new()
		if json.parse(text) != OK or typeof(json.data) != TYPE_DICTIONARY:
			push_warning("WebSocket 帧解析失败：%s" % text)
			continue
		var frame: Dictionary = json.data
		var frame_type := str(frame.get("type", ""))
		var data: Variant = frame.get("data", {})
		var data_dict: Dictionary = data if typeof(data) == TYPE_DICTIONARY else {}
		var server_time := int(frame.get("server_time", 0))
		if server_time > 0:
			Net.apply_server_time(server_time)

		match frame_type:
			"hello":
				account_id = str(data_dict.get("account_id", ""))
			"pong":
				_last_pong_ms = now_ms()
			"error":
				push_warning("WebSocket 返回错误：%s" % str(frame.get("msg", "")))
			"":
				pass
			_:
				events_received += 1
				last_event_type = frame_type
				ws_event.emit(frame_type, data_dict)

func _send_ping() -> void:
	_ping_left = PING_INTERVAL
	if _socket.get_ready_state() != WebSocketPeer.STATE_OPEN:
		return
	_req_seq += 1
	_socket.send_text(JSON.stringify({"type": "ping", "req_id": "c%d" % _req_seq}))

func _close_and_retry() -> void:
	if _socket.get_ready_state() != WebSocketPeer.STATE_CLOSED:
		_socket.close(1000, "heartbeat timeout")
	disconnected.emit()
	_schedule_reconnect("心跳超时")

func _schedule_reconnect(_reason: String) -> void:
	_state = State.WAITING_RECONNECT
	_wait_left = _backoff
	_backoff = minf(_backoff * 2.0, MAX_BACKOFF)
	disconnected.emit()

func now_ms() -> int:
	return Net.server_now_ms()

## 场景侧强制重连（例如切回前台）
func ensure_connected() -> void:
	if _state == State.OPEN or _state == State.CONNECTING:
		return
	if _url == "":
		connect_ws()
	else:
		_state = State.WAITING_RECONNECT
		_wait_left = 0.0
