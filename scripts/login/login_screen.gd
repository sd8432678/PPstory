extends Control
## 登录页（阶段 1）：填写服务端地址 + 账号 + 密码，登录成功后进入农场。

const FARM_SCENE := "res://scenes/farm/farm.tscn"

@onready var _server_edit: LineEdit = %ServerEdit
@onready var _user_edit: LineEdit = %UserEdit
@onready var _pass_edit: LineEdit = %PassEdit
@onready var _login_button: Button = %LoginBtn
@onready var _status_label: Label = %StatusLabel

func _ready() -> void:
	_server_edit.text = Net.base_url
	_login_button.pressed.connect(_on_login_pressed)
	_pass_edit.text_submitted.connect(func(_text: String) -> void: _on_login_pressed())
	_status_label.text = "占位登录：账号密码由服务端校验"

func _on_login_pressed() -> void:
	var server := _server_edit.text.strip_edges()
	if server == "":
		_status_label.text = "请填写服务端地址"
		return
	var username := _user_edit.text.strip_edges()
	if username == "":
		_status_label.text = "请填写账号"
		return

	Net.set_base_url(server)
	_set_busy(true)
	_status_label.text = "登录中…"

	var result: Dictionary = await Net.login(username, _pass_edit.text)
	if not bool(result.get("ok", false)):
		_set_busy(false)
		_status_label.text = "登录失败：" + str(result.get("message", ""))
		return

	_status_label.text = "登录成功，进入农场"
	get_tree().change_scene_to_file(FARM_SCENE)

func _set_busy(value: bool) -> void:
	_login_button.disabled = value
	_server_edit.editable = not value
	_user_edit.editable = not value
	_pass_edit.editable = not value
