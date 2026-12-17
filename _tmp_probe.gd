extends SceneTree
## 临时探针：打印客户端设备号与服务端地址（联调用，不提交）

func _initialize() -> void:
	var net := root.get_node_or_null("Net")
	if net == null:
		print("NO_NET")
	else:
		print("DEVICE=", net.device_id)
		print("BASE=", net.base_url)
	quit()
