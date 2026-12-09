//go:build desktop

package app

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Mag1cFall/AIStudio2API/internal/desktop"
)

// prepareShell 让更新器辅助进程完成替换，切换到桌面版数据目录，setup 时使用启动它的控制台
func prepareShell(args []string) error {
	desktop.HandleUpdateHelper()
	directory, err := desktopDataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	if err := os.Chdir(directory); err != nil {
		return err
	}
	if len(args) != 0 && args[0] == "setup" {
		attachConsole()
	}
	return nil
}

// linkWebKitHelpers 在数据目录链接 AppImage 打包的 WebKit 辅助进程目录，打包的 libwebkit2gtk 以相对当前目录的路径启动辅助进程
func linkWebKitHelpers() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	helpers, err := filepath.Glob(filepath.Join(filepath.Dir(executable), "..", "lib", "webkit*gtk-*"))
	if err != nil || len(helpers) == 0 {
		return err
	}
	link := filepath.Base(helpers[0])
	if err := os.Remove(link); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Symlink(helpers[0], link)
}

// desktopDataDir 返回桌面版数据目录：Windows 为可执行文件所在目录，其他系统为用户配置目录下的 AIStudio2API
func desktopDataDir() (string, error) {
	if runtime.GOOS == "windows" {
		executable, err := os.Executable()
		if err != nil {
			return "", err
		}
		return filepath.Dir(executable), nil
	}
	directory, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "AIStudio2API"), nil
}

// uiShell 为桌面版的管理界面宿主：窗口与托盘
type uiShell struct {
	app *desktop.App
}

// newShell 创建桌面应用宿主（Windows WebView2 数据写入可写的候选目录，首选 %LocalAppData%\AIStudio2API\WebView2）
// open 为 false 时隐藏窗口仅驻留托盘；hideDock 为 true 时 macOS 隐藏 Dock 图标；stop 在退出前结束生成服务
func newShell(open, hideDock bool, stop func(urgent bool)) *uiShell {
	return &uiShell{app: desktop.New(open, hideDock, webviewDataDir(), stop)}
}

// webviewDataDir 返回可写的 WebView2 数据目录：优先 %LocalAppData%，被拒绝时退到可执行文件旁与临时目录
// 受限账户或 AppContainer 下 %LocalAppData% 会返回 Access is denied，此时 WebView2 无法创建控制器并报 800700aa
func webviewDataDir() string {
	candidates := make([]string, 0, 3)
	if cache, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, filepath.Join(cache, "AIStudio2API", "WebView2"))
	}
	if executable, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(executable), "LocalAppData", "AIStudio2API", "WebView2"))
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "AIStudio2API", "WebView2"))
	var failures []string
	for _, directory := range candidates {
		if err := usableDataDir(directory); err == nil {
			slog.Info("WebView2 数据目录", "path", directory)
			return directory
		} else {
			failures = append(failures, err.Error())
		}
	}
	slog.Warn("WebView2 数据目录均不可写，沿用首选路径", "path", candidates[0], "failures", strings.Join(failures, " | "))
	return candidates[0]
}

// usableDataDir 创建目录并写入探针文件，确认该目录确实可写
func usableDataDir(directory string) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	probe := filepath.Join(directory, "writable.probe")
	file, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Remove(probe)
}

// pickPath 返回以系统对话框选择账户目录的函数
func (s *uiShell) pickPath() func(start string) (string, error) {
	return s.app.PickPath
}

// run 运行窗口与托盘：服务就绪前显示启动画面，就绪后显示管理页面，启动失败时显示错误对话框后退出
func (s *uiShell) run(ctx context.Context, start func() (serviceReady, error)) error {
	if err := linkWebKitHelpers(); err != nil {
		return err
	}
	return s.app.Run(ctx, func() (string, error) {
		service, err := start()
		return service.url, err
	})
}
