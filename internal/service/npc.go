package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/store"
)

// NPCFarmDef NPC 农场定义（来自配置 theft.npcFarms）。
type NPCFarmDef struct {
	Key      string
	Nickname string
	Level    int
	Plots    []NPCPlotDef
}

// NPCPlotDef NPC 地块模板：种什么、封盘产量多少。
type NPCPlotDef struct {
	Index      int
	CropID     string
	YieldTotal int
}

// NPCOptions NPC 农场参数。
type NPCOptions struct {
	// Respawn 作物恢复周期：到期把所有 NPC 地块重置为成熟满产。
	Respawn  time.Duration
	MaxPlots int
	Farms    []NPCFarmDef
}

// NPCService 维护 NPC 农场：启动时建号/对齐模板，运行期周期恢复作物。
// NPC 是真实账号（正常地块、正常偷菜结算），只是不进新手保护、排序永远排在真实玩家之后。
type NPCService struct {
	store   store.Store
	catalog *game.Catalog
	opts    NPCOptions
	now     func() time.Time
}

// NewNPCService 创建 NPC 农场服务。
func NewNPCService(st store.Store, catalog *game.Catalog, opts NPCOptions) *NPCService {
	if opts.Respawn <= 0 {
		opts.Respawn = 30 * time.Minute
	}
	if opts.MaxPlots <= 0 {
		opts.MaxPlots = 24
	}
	return &NPCService{store: st, catalog: catalog, opts: opts, now: time.Now}
}

// DeviceID NPC 固定账号的登录标识，重启不会重复建号。
func (s *NPCService) DeviceID(key string) string { return "npc_" + key }

// Ensure 启动时对齐所有 NPC 农场：缺号则创建，已有则按配置重置地块与昵称。
func (s *NPCService) Ensure(ctx context.Context) error {
	return s.restoreAll(ctx, "startup")
}

// Run 周期恢复作物，直到进程退出。
func (s *NPCService) Run(ctx context.Context) {
	if len(s.opts.Farms) == 0 {
		return
	}
	ticker := time.NewTicker(s.opts.Respawn)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.restoreAll(ctx, "respawn"); err != nil {
				slog.Error("NPC 农作物恢复失败", "err", err)
			}
		}
	}
}

func (s *NPCService) restoreAll(ctx context.Context, reason string) error {
	if len(s.opts.Farms) == 0 {
		return nil
	}
	for _, farm := range s.opts.Farms {
		acct, created, err := s.store.GetOrCreateAccount(ctx, s.DeviceID(farm.Key), farm.Nickname, func(a *domain.Account) error {
			a.IsNPC = true
			return nil
		})
		if err != nil {
			return fmt.Errorf("NPC 农场 %s 建号失败: %w", farm.Key, err)
		}
		if err := s.store.Update(ctx, func(tx store.Tx) error {
			a, err := tx.Account(ctx, acct.ID)
			if err != nil {
				return err
			}
			s.applyTemplate(a, farm, s.now())
			return nil
		}); err != nil {
			return fmt.Errorf("NPC 农场 %s 恢复失败: %w", farm.Key, err)
		}
		slog.Info("NPC 农场就绪", "reason", reason, "key", farm.Key, "account_id", acct.ID,
			"nickname", farm.Nickname, "level", farm.Level, "plots", len(farm.Plots), "created", created)
	}
	return nil
}

// applyTemplate 把账号重置为配置模板：等级/昵称/地块，所有配置地块直接成熟满产。
// PlantedAt 按作物生长时长回推，RipeAt 用当前时间，保证前端进度条与“已成熟”一致。
func (s *NPCService) applyTemplate(a *domain.Account, farm NPCFarmDef, now time.Time) {
	nowMs := now.UnixMilli()
	a.IsNPC = true
	a.Nickname = farm.Nickname
	a.Level = farm.Level
	a.LastLoginAt = now.Unix()
	a.UpdatedAt = nowMs
	if len(a.Plots) < s.opts.MaxPlots {
		plots := make([]domain.Plot, s.opts.MaxPlots)
		copy(plots, a.Plots)
		for i := range plots {
			plots[i].Index = i
		}
		a.Plots = plots
	}
	for i := range a.Plots {
		a.Plots[i] = domain.Plot{Index: i}
	}
	a.PlotCount = len(farm.Plots)
	for _, def := range farm.Plots {
		if def.Index < 0 || def.Index >= len(a.Plots) {
			continue
		}
		growSeconds := int64(3600)
		if crop, ok := s.catalog.Crop(def.CropID); ok && crop.GrowSeconds > 0 {
			growSeconds = int64(crop.GrowSeconds)
		}
		plantedAt := nowMs - growSeconds*1000
		if plantedAt <= 0 {
			plantedAt = 1
		}
		a.Plots[def.Index] = domain.Plot{
			Index: def.Index, Unlocked: true, State: domain.PlotStateGrowing,
			CropID: def.CropID, PlantedAt: plantedAt, RipeAt: nowMs,
			YieldTotal: def.YieldTotal, StolenQty: 0, StealCount: 0,
		}
	}
}
