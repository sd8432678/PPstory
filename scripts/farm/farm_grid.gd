class_name FarmGrid
extends Node2D
## 占位农场网格：按列/行实例化占位地块，仅用于验证工程可运行与布局。
## 不包含种植、生长、收获、交互等任何玩法逻辑。

const PLOT_TILE_SCENE: PackedScene = preload("res://scenes/farm/plot_tile.tscn")

## 网格列数
@export var columns: int = 6
## 网格行数
@export var rows: int = 4
## 单个地块尺寸（与占位贴图一致，96x96）
@export var tile_size: Vector2 = Vector2(96, 96)
## 地块间距
@export var spacing: Vector2 = Vector2(12, 12)

func _ready() -> void:
	_build_grid()

## 网格内容总尺寸，供相机取景使用（坐标原点为网格左上角）
func get_content_size() -> Vector2:
	return Vector2(
		columns * tile_size.x + maxi(columns - 1, 0) * spacing.x,
		rows * tile_size.y + maxi(rows - 1, 0) * spacing.y
	)

func _build_grid() -> void:
	for child in get_children():
		child.queue_free()

	for row in rows:
		for column in columns:
			var plot: PlotTile = PLOT_TILE_SCENE.instantiate()
			plot.position = Vector2(column, row) * (tile_size + spacing) + tile_size * 0.5
			add_child(plot)
			plot.setup(column, row)
