package mcpbridge

import (
	"context"
	"net"
	"os"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func endpoint() (string, *windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", nil, err
	}
	sid := user.User.Sid
	return `\\.\pipe\ArcheryDesktop-MCP-v1-` + sid.String(), sid, nil
}

// go-winio 拒绝远程管道连接。仅允许当前用户访问，客户端另核对管道所有者。
func Listen() (net.Listener, error) {
	path, sid, err := endpoint()
	if err != nil {
		return nil, err
	}
	return winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: "O:" + sid.String() + "D:P(A;;GA;;;" + sid.String() + ")"})
}

func localPeer(net.Conn) bool { return true } // 由命名管道的访问控制列表校验。

func dial(ctx context.Context) (net.Conn, error) {
	path, sid, err := endpoint()
	if err != nil {
		return nil, err
	}
	c, err := winio.DialPipeContext(ctx, path)
	if err != nil {
		return nil, err
	}
	if file, ok := c.(interface{ Fd() uintptr }); ok {
		sd, e := windows.GetSecurityInfo(windows.Handle(file.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if e == nil {
			owner, _, e := sd.Owner()
			if e == nil && sid.Equals(owner) {
				return c, nil
			}
		}
	}
	c.Close()
	return nil, os.ErrPermission
}
