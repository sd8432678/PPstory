class_name FarmHighlight
extends Node2D
## 透视田格高亮/压暗：按单格四角画多边形（选中、多选、下一块、锁定压暗共用）。
## 四角由 FarmGrid.cell_polygon() 给出，随四点透视一起变形。

var points := PackedVector2Array()
var fill_color := Color(1, 0.92, 0.45, 0.18)
var line_color := Color(1, 0.92, 0.45, 0.95)
var line_width := 3

func configure_polygon(pts: PackedVector2Array, fill: Color, line: Color, width: int = 3) -> void:
	points = pts
	fill_color = fill
	line_color = line
	line_width = width
	queue_redraw()

func _draw() -> void:
	if points.size() < 3:
		return
	if fill_color.a > 0.0:
		draw_colored_polygon(points, fill_color)
	if line_width > 0 and line_color.a > 0.0:
		var closed := points.duplicate()
		closed.append(points[0])
		draw_polyline(closed, line_color, float(line_width), true)
