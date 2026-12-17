extends Control
## 登录页：按服务端 v1 走游客登录（设备号即账号），成功后进入农场。

const FARM_SCENE := "res://scenes/farm/farm.tscn"

@onready var _server_edit: LineEdit = %ServerEdit
@onready var _nick_edit: LineEdit = %NickEdit
@onready var _device_label: Label = %DeviceLabel
@onready var _login_button: Button = %LoginBtn
@onready var _status_label: Label = %StatusLabel

func _ready() -> void:
	_server_edit.text = Net.base_url
	_device_label.text = "设备号：%s" % Net.device_id
	_login_button.pressed.connect(_on_login_pressed)
	_nick_edit.text_submitted.connect(func(_text: String) -> void: _on_login_pressed())

func _on_login_pressed() -> void:
	var server := _server_edit.text.strip_edges()
	if server == "":
		_status_label.text = "请填写服务端地址"
		return

	Net.set_base_url(server)
	_set_busy(true)
	_status_label.text = "登录中…"

	var result: Dictionary = await Net.guest_login(_nick_edit.text.strip_edges())
	if not bool(result.get("ok", false)):
		_set_busy(false)
		_status_label.text = "登录失败：" + str(result.get("msg", ""))
		return

	_status_label.text = "登录成功，进入农场"
	Ws.connect_ws()
	get_tree().change_scene_to_file(FARM_SCENE)

func _set_busy(value: bool) -> void:
	_login_button.disabled = value
	_server_edit.editable = not value
	_nick_edit.editable = not value
