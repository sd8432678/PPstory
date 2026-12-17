extends SceneTree
## 临时探针：验证 Godot HTTPRequest 是否走 network/http_proxy 设置

func _initialize() -> void:
	ProjectSettings.set_setting("network/http_proxy/host", "127.0.0.1")
	ProjectSettings.set_setting("network/http_proxy/port", 18080)
	_go.call_deferred()

func _go() -> void:
	await process_frame
	var http := HTTPRequest.new()
	root.add_child(http)
	var err := http.request("http://150.158.110.58:8080/healthz")
	print("start=", error_string(err))
	var res: Array = await http.request_completed
	print("result=", res[0], " status=", res[1], " body=", res[3].get_string_from_utf8())
	# 再用 HTTPClient 手动代理，确认代理可用
	var client := HTTPClient.new()
	var perr := client.connect_to_host("150.158.110.58", 8080)
	print("client_connect=", error_string(perr))
	var waited := 0
	while client.get_status() == HTTPClient.STATUS_CONNECTING and waited < 100:
		client.poll()
		await process_frame
		waited += 1
	print("status=", client.get_status())
	quit()
