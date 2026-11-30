package r18sync

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/family-flix/api/internal/config"
	"github.com/family-flix/api/internal/r18config"
	"github.com/family-flix/api/pkg/r18"
)

func Main() {
	app_config, err := config.New()
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}
	_, sync_config, err := r18config.Load(app_config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载 R18 配置失败: %v\n", err)
		os.Exit(1)
	}

	store, err := r18.NewStore(sync_config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "打开 R18 本地数据库失败: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	fmt.Fprintf(os.Stderr, "正在同步 R18.dev 数据到 %s ...\n", sync_config.Directory)
	result, err := store.Sync(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "同步 R18 数据库失败: %v\n", err)
		os.Exit(1)
	}
	output := struct {
		Result r18.SyncResult `json:"result"`
		Status r18.Status     `json:"status"`
	}{Result: result, Status: store.Status()}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		fmt.Fprintf(os.Stderr, "输出同步结果失败: %v\n", err)
		os.Exit(1)
	}
}
