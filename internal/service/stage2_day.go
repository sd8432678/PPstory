package service

import "time"

// stage2DayStart 返回阶段 2 游戏日起点（默认 Asia/Shanghai，刷新小时由配置决定）。
func stage2DayStart(now time.Time, loc *time.Location, hour int) time.Time {
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	t := now.In(loc)
	day := time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, loc)
	if day.After(t) {
		day = day.AddDate(0, 0, -1)
	}
	return day
}
