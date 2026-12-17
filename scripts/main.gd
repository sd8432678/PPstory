extends Node2D
## 主场景装配入口：只设置取景，让占位网格居中显示。
## 玩法、协议、存档等逻辑后续再接入，不在骨架阶段实现。

## 顶部给 HUD 预留的空间，避免网格被信息面板遮挡
const TOP_HUD_MARGIN: float = 48.0

@onready var _farm_grid: FarmGrid = $FarmGrid
@onready var _camera: Camera2D = $Camera2D

func _ready() -> void:
	# 相机上移，使网格在屏幕上整体下移，给顶部 HUD 让出位置
	_camera.position = _farm_grid.get_content_size() * 0.5 - Vector2(0.0, TOP_HUD_MARGIN)
