// Package mcpcli 为独立助手和 Windows 便携版提供相同的 stdio 入口。
package mcpcli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"archery-desktop/internal/mcpbridge"
	"archery-desktop/internal/mcpproto"
)

func Run(version string, args []string) error {
	if len(args) == 1 && args[0] == "--new-client" {
		key, id := mcpbridge.GenerateKey()
		fmt.Println("# 仅为单个客户端保存下方私钥，勿发给模型或提交至仓库。公钥指纹", id)
		fmt.Printf("[mcp_servers.archery.env]\nARCHERY_MCP_CLIENT_KEY = %q\n", key)
		return nil
	}
	if len(args) != 0 {
		return errors.New("仅支持无参数启动或 --new-client")
	}
	client, err := mcpbridge.NewClient(os.Getenv("ARCHERY_MCP_CLIENT_KEY"))
	if err != nil {
		return err
	}
	defer client.Close()
	return mcpproto.Serve(context.Background(), os.Stdin, os.Stdout, version, client.Call)
}
