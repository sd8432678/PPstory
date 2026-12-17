class_name PlotTile
extends Node2D
## 占位地块：只负责显示占位贴图与地块编号，不含任何玩法逻辑。
## 美术接入后由正式地块场景替换。

@onready var _coord_label: Label = $CoordLabel

## 设置地块编号，如 A1、B3（列为字母，行为数字，均从 1 开始）
func setup(column: int, row: int) -> void:
	var letters := "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	_coord_label.text = letters.substr(column % letters.length(), 1) + str(row + 1)
