extends CanvasLayer
## 农场背景占位层：草地底色 + 草地纹理平铺，避免地块浮在黑底上。
## 正式背景图到位后：把图放到 res://assets/art/backgrounds/farm_background.png
## （或调用 set_art_background(path)），会自动覆盖占位层，其它代码无需改动。

## 美术 B 版底图（1280×720，已按 B 相机重投影；文件不存在时保持占位草地）
const ART_BACKGROUND_PATH := "res://assets/art/farm_rect/bg/farm_bg_B.png"
const DEFAULT_BASE_COLOR := Color(0.267, 0.404, 0.239, 1.0)

@export var base_color: Color = DEFAULT_BASE_COLOR
@export var pattern_texture: Texture2D
@export var pattern_alpha: float = 0.20

@onready var _ground: ColorRect = $Ground
@onready var _pattern: TextureRect = $GrassPattern
@onready var _art: TextureRect = $ArtBackground

func _ready() -> void:
	_ground.color = base_color
	_pattern.visible = pattern_texture != null
	if pattern_texture != null:
		_pattern.texture = pattern_texture
		_pattern.modulate = Color(1, 1, 1, pattern_alpha)
	else:
		_pattern.visible = false
	if ResourceLoader.exists(ART_BACKGROUND_PATH):
		set_art_background(ART_BACKGROUND_PATH)
	else:
		_art.visible = false

## 接口：美术背景图接入（路径不存在返回 false，继续用占位底色）
func set_art_background(path: String) -> bool:
	if path == "" or not ResourceLoader.exists(path):
		return false
	var texture := load(path) as Texture2D
	if texture == null:
		return false
	_art.texture = texture
	_art.visible = true
	return true

func set_base_color(color: Color) -> void:
	base_color = color
	_ground.color = color

func use_placeholder() -> void:
	_art.visible = false
