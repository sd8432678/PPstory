package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/store"
)

// TestConcurrentTribeOrderSettlementOnce 回归用例（需真实 MySQL）：
// 两个实例同时提交“同一笔剩余需求”时，只允许一笔成功并结算一次；
// 不允许两笔都成功导致交付总量超额、订单却仍 open（奖励不发）。
//
//	PPSTORY_TEST_MYSQL_DSN='root@unix(/var/run/mysqld/mysqld.sock)/ppstory_staging' \
//	  go test ./internal/store/mysql -run ConcurrentTribeOrderSettlement -v
func TestConcurrentTribeOrderSettlementOnce(t *testing.T) {
	dsn := os.Getenv("PPSTORY_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("未设置 PPSTORY_TEST_MYSQL_DSN，跳过部落订单并发结算用例")
	}
	ctx := context.Background()
	st, err := Open(ctx, Options{DSN: dsn, MaxOpenConns: 20, MaxIdleConns: 20})
	if err != nil {
		t.Fatalf("连接 MySQL 失败: %v", err)
	}
	defer st.Close()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("打开校验连接失败: %v", err)
	}
	defer db.Close()

	prefix := fmt.Sprintf("e2e_tsettle_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, `DELETE FROM tribe_order_delivery WHERE order_id LIKE ?`, prefix+"%")
		_, _ = db.ExecContext(ctx, `DELETE FROM tribe_order WHERE id LIKE ?`, prefix+"%")
		_, _ = db.ExecContext(ctx, `DELETE FROM tribe WHERE name LIKE ?`, prefix+"%")
		_, _ = db.ExecContext(ctx, `DELETE FROM accounts WHERE device_id LIKE ?`, prefix+"%")
	})

	ids := make([]string, 2)
	for i := range ids {
		a, _, err := st.GetOrCreateAccount(ctx, fmt.Sprintf("%s_%d", prefix, i), "", func(a *domain.Account) error {
			a.Inventory = map[string]int64{"potato": 100}
			a.Plots = make([]domain.Plot, 24)
			for p := range a.Plots {
				a.Plots[p] = domain.Plot{Index: p, Unlocked: p < 6, State: domain.PlotStateEmpty}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("准备账号失败: %v", err)
		}
		ids[i] = a.ID
	}
	res, err := db.ExecContext(ctx,
		`INSERT INTO tribe (name, tag, level, contribution_points, member_count, leader_id, created_at, updated_at)
		 VALUES (?, 'TST1', 3, 1200, 2, ?, 0, 0)`, prefix, ids[0])
	if err != nil {
		t.Fatalf("准备部落失败: %v", err)
	}
	tid, _ := res.LastInsertId()
	orderID := prefix + "_o"
	raw, _ := json.Marshal([]domain.TribeOrderRequirement{{ItemID: "potato", Qty: 40}})
	if _, err := db.ExecContext(ctx,
		`INSERT INTO tribe_order (id, tribe_id, week_start_at, slot_index, status, requirements, reward_coins, reward_xp, created_at, settled_at)
		 VALUES (?, ?, ?, 0, 'open', ?, 1000, 100, 0, 0)`,
		orderID, tid, time.Now().UnixMilli(), string(raw)); err != nil {
		t.Fatalf("准备订单失败: %v", err)
	}

	// 两人同时提交“整单剩余 40”：只有一笔能成立并结算。
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, errs[i] = st.DeliverTribeOrder(ctx, domain.TribeDeliverRequest{
				OrderID: orderID, AccountID: ids[i],
				Items:    []domain.ItemQty{{ItemID: "potato", Qty: 40}},
				MinShare: 0, MaxShare: 1, MinContrib: 1, TPPerOrder: 100,
				NowMs: time.Now().UnixMilli(),
			})
		}(i)
	}
	wg.Wait()

	okCount := 0
	for _, err := range errs {
		if err == nil {
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("并发交付应恰好 1 笔成功，实际 %d 笔（errs=%v）", okCount, errs)
	}
	var settled int
	var delivered int64
	var tp int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tribe_order WHERE id=? AND status='settled' AND settled_at>0`, orderID).Scan(&settled); err != nil {
		t.Fatalf("查询订单状态失败: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(delivered_qty),0) FROM tribe_order_delivery WHERE order_id=?`, orderID).Scan(&delivered); err != nil {
		t.Fatalf("查询交付量失败: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT contribution_points FROM tribe WHERE id=?`, tid).Scan(&tp); err != nil {
		t.Fatalf("查询部落 TP 失败: %v", err)
	}
	if settled != 1 || delivered != 40 || tp != 1300 {
		t.Fatalf("结算结果异常: settled=%d delivered=%d tp=%d（期望 1/40/1300）", settled, delivered, tp)
	}

	// 已结算订单不允许再交付。
	_, _, err = st.DeliverTribeOrder(ctx, domain.TribeDeliverRequest{
		OrderID: orderID, AccountID: ids[0], Items: []domain.ItemQty{{ItemID: "potato", Qty: 1}},
		MinShare: 0, MaxShare: 1, MinContrib: 1, NowMs: time.Now().UnixMilli(),
	})
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("已结算订单再次交付应返回 ErrConflict，实际 %v", err)
	}
}
