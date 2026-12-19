class_name FarmHighlight
extends Node2D
## 圆角方砖高亮/压暗层：配合斜铺矩形田板，按格子尺寸画圆角矩形。
## 选中、多选、下一块可解锁、锁定压暗都复用本节点。

var tile_size := Vector2(104, 96)
var fill_color := Color(1, 0.92, 0.45, 0.18)
var line_color := Color(1, 0.92, 0.45, 0.95)
var line_width := 3
var corner_radius := 10

func _draw() -> void:
	var style := StyleBoxFlat.new()
	style.bg_color = fill_color
	style.border_color = line_color
	style.set_border_width_all(line_width)
	style.set_corner_radius_all(corner_radius)
	style.corner_detail = 6
	style.anti_aliasing = true
	draw_style_box(style, Rect2(Vector2.ZERO, tile_size))

func configure(size: Vector2, fill: Color, line: Color, width: int = 3, radius: int = 10) -> void:
	tile_size = size
	fill_color = fill
	line_color = line
	line_width = width
	corner_radius = radius
	queue_redraw()
