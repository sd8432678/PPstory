package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
)

// 并发建号曾在订单行上偶发 1213 死锁并直接 500，这里锁定“死锁可识别”的判定。
func TestIsRetryableDeadlock(t *testing.T) {
	deadlock := &mysqldriver.MySQLError{Number: 1213, Message: "Deadlock found when trying to get lock"}
	if !isRetryable(deadlock) {
		t.Fatal("1213 应判定为可重试")
	}
	wrapped := fmt.Errorf("mysql: 保存订单需求失败: %w", deadlock)
	if !isRetryable(wrapped) {
		t.Fatal("包装后的 1213 应判定为可重试")
	}
	if isRetryable(fmt.Errorf("mysql: 连接断开")) {
		t.Fatal("普通错误不应判定为可重试")
	}
}

// TestConcurrentCreateAccountRetriesDeadlock 回归用例：
// 并发建号（每个账号带 24 个地块 + 3 张订单）不允许因 1213 直接失败。
// 需要真实 MySQL，设置 PPSTORY_TEST_MYSQL_DSN 后执行：
//
//	PPSTORY_TEST_MYSQL_DSN='root@unix(/var/run/mysqld/mysqld.sock)/ppstory_staging' go test ./internal/store/mysql -run ConcurrentCreate -v
func TestConcurrentCreateAccountRetriesDeadlock(t *testing.T) {
	dsn := os.Getenv("PPSTORY_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("未设置 PPSTORY_TEST_MYSQL_DSN，跳过并发建号集成用例")
	}
	ctx := context.Background()
	st, err := Open(ctx, Options{DSN: dsn, MaxOpenConns: 30, MaxIdleConns: 30})
	if err != nil {
		t.Fatalf("连接 MySQL 失败: %v", err)
	}
	defer st.Close()

	prefix := fmt.Sprintf("e2e_deadlock_%d", time.Now().UnixNano())
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("打开清理连接失败: %v", err)
	}
	defer db.Close()
	defer db.ExecContext(ctx, `DELETE FROM accounts WHERE device_id LIKE ?`, prefix+"%")

	const workers = 40
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, created, err := st.GetOrCreateAccount(ctx, fmt.Sprintf("%s_%02d", prefix, i), "",
				func(a *domain.Account) error {
					a.Inventory = map[string]int64{"wheat_seed": 30}
					a.Plots = make([]domain.Plot, 24)
					for p := range a.Plots {
						a.Plots[p] = domain.Plot{Index: p, Unlocked: p < 6, State: domain.PlotStateEmpty}
					}
					for o := 0; o < 3; o++ {
						a.Orders = append(a.Orders, domain.Order{
							ID:           idgen.New("ord"),
							AccountID:    a.ID,
							Status:       domain.OrderStatusOpen,
							Requirements: []domain.ItemQty{{ItemID: "wheat", Qty: 20}},
							RewardCoins:  96,
							CreatedAt:    time.Now().UnixMilli(),
							ExpiresAt:    time.Now().Add(24 * time.Hour).UnixMilli(),
						})
					}
					return nil
				})
			if err != nil {
				errs[i] = err
			} else if !created {
				errs[i] = fmt.Errorf("账号已存在: %s", prefix)
			}
		}(i)
	}
	wg.Wait()
	failed := 0
	for i, err := range errs {
		if err != nil {
			failed++
			t.Errorf("第 %d 个并发建号失败: %v", i, err)
		}
	}
	if failed > 0 {
		t.Fatalf("%d/%d 并发建号失败（1213 未被重试）", failed, workers)
	}
}
