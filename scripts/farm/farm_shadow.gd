class_name FarmShadow
extends Node2D
## 落地阴影占位：默认用柔边椭圆（不依赖贴图），美术给阴影图后 set_texture() 直接替换。
## 尺寸按椭圆长短半轴配置，调用方按物体脚底宽度给值；阴影随所在父节点（田板）一起旋转。

const ART_SHADOW_PATH := "res://assets/art/fx/shadow_soft.png"

## 半轴：x = 左右半径，y = 上下半径
@export var radius := Vector2(40, 14)
## 核心浓度（多层叠加后视觉更淡）
@export var strength := 0.18
## 柔边圈数：外圈更大更淡
@export var rings := 3

var _texture: Texture2D = null

func _ready() -> void:
	# 美术阴影贴图到位后自动接管，无需改调用方
	if ResourceLoader.exists(ART_SHADOW_PATH):
		_texture = load(ART_SHADOW_PATH)
		queue_redraw()

func configure(new_radius: Vector2, new_strength: float = 0.18) -> void:
	radius = new_radius
	strength = new_strength
	queue_redraw()

func set_texture(texture: Texture2D) -> void:
	_texture = texture
	queue_redraw()

func _draw() -> void:
	if radius.x <= 0.0 or radius.y <= 0.0:
		return
	if _texture != null:
		draw_texture_rect(_texture, Rect2(-radius, radius * 2.0), false)
		return
	# 无贴图时：同心椭圆叠加模拟柔边，外圈更大更淡
	var squash := Vector2(1.0, radius.y / radius.x)
	for i in range(rings, 0, -1):
		var grow := 1.0 + 0.3 * float(i - 1)
		draw_set_transform(Vector2.ZERO, 0.0, squash)
		draw_circle(Vector2.ZERO, radius.x * grow, Color(0, 0, 0, strength / float(i)), true, -1.0, true)
	draw_set_transform(Vector2.ZERO, 0.0, Vector2.ONE)
