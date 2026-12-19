class_name FarmBackground
extends Node2D
## 世界层背景（不再用 CanvasLayer）：随相机一同缩放，保证田板与底图永远对齐。
## - Art：美术 B 版底图，按设计尺寸 1280×720 放在世界原点，不拉伸；
## - Backdrop：超大面积纯色草地垫底，视口比设计尺寸大时不会露黑边（背景按 cover 语义向外延伸）。

## persp2 可裁切底图（1920×1440，安全区 1280×720 起点 (320,360)），按 cover 铺满视口
const ART_BACKGROUND_PATH := "res://assets/art/farm_rect/persp2/bg/farm_bg_persp2_bleed.png"
const DEFAULT_BASE_COLOR := Color(0.267, 0.404, 0.239, 1.0)
## 垫底草地的世界范围：设计尺寸四周各留 2400px 余量
const BACKDROP_MARGIN := 2400.0
const ART_SIZE := Vector2(1280, 720)
## bleed 图的安全区原点：世界 (0,0) 对应图内 (320,360)
const BLEED_ORIGIN := Vector2(320, 360)
const BLEED_SIZE := Vector2(1920, 1440)

@export var base_color: Color = DEFAULT_BASE_COLOR

@onready var _backdrop: Sprite2D = $Backdrop
@onready var _art: Sprite2D = $Art

func _ready() -> void:
	_ensure_backdrop_texture()
	_backdrop.position = -Vector2(BACKDROP_MARGIN, BACKDROP_MARGIN)
	_backdrop.scale = Vector2(ART_SIZE.x + BACKDROP_MARGIN * 2.0, ART_SIZE.y + BACKDROP_MARGIN * 2.0)
	_backdrop.modulate = base_color
	if ResourceLoader.exists(ART_BACKGROUND_PATH):
		set_art_background(ART_BACKGROUND_PATH)
	else:
		_art.visible = false

func _ensure_backdrop_texture() -> void:
	if _backdrop.texture != null:
		return
	var image := Image.create(1, 1, false, Image.FORMAT_RGBA8)
	image.fill(Color.WHITE)
	_backdrop.texture = ImageTexture.create_from_image(image)

## 接美术图：传绝对/相对 res:// 路径；返回是否接上
func set_art_background(path: String) -> bool:
	if not ResourceLoader.exists(path):
		_art.visible = false
		return false
	var texture: Texture2D = load(path)
	if texture == null:
		_art.visible = false
		return false
	_art.texture = texture
	_art.centered = false
	var texture_size := Vector2(texture.get_width(), texture.get_height())
	if texture_size.x >= BLEED_SIZE.x:
		# bleed 图：按图内安全区原点反推世界位置，1:1 铺（超出设计画布的部分就是可裁切余量）
		_art.position = -BLEED_ORIGIN
		_art.scale = BLEED_SIZE / texture_size
	else:
		_art.position = Vector2.ZERO
		_art.scale = ART_SIZE / texture_size
	_art.visible = true
	return true

func set_base_color(color: Color) -> void:
	base_color = color
	if _backdrop != null:
		_backdrop.modulate = color

func use_placeholder() -> void:
	if _art != null:
		_art.visible = false
