//go:build darwin

package updater

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func CleanupOldBinary() {}

func appBundlePath(execPath string) string {
	dir := filepath.Clean(execPath)
	for {
		if strings.HasSuffix(strings.ToLower(dir), ".app") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func installVerifiedAsset(zipPath string, beforeReplace func()) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("определение пути приложения: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	destApp := appBundlePath(exe)
	if destApp == "" {
		return errors.New("автообновление доступно только для установленного Shifrus.app")
	}

	parentDir := filepath.Dir(destApp)
	stageDir, err := os.MkdirTemp(parentDir, ".shifrus-stage-*")
	if err != nil {
		return errors.New("нет прав на запись в папку приложения — перенесите Shifrus.app в «Программы»")
	}
	defer os.RemoveAll(stageDir)

	cmd := exec.Command("/usr/bin/ditto", "-x", "-k", zipPath, stageDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("распаковка обновления: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	newApp := filepath.Join(stageDir, "Shifrus.app")
	newExec := filepath.Join(newApp, "Contents", "MacOS", "shifrus")
	if info, err := os.Stat(newExec); err != nil || info.IsDir() {
		return errors.New("в архиве обновления не найден исполняемый файл приложения")
	}

	_ = exec.Command("/usr/bin/xattr", "-cr", newApp).Run()

	if beforeReplace != nil {
		beforeReplace()
	}

	backupApp := filepath.Join(parentDir, fmt.Sprintf(".Shifrus.backup-%d.app", time.Now().UnixNano()))
	if err := os.Rename(destApp, backupApp); err != nil {
		return fmt.Errorf("подготовка замены приложения: %w", err)
	}

	if err := os.Rename(newApp, destApp); err != nil {
		_ = os.Rename(backupApp, destApp)
		return fmt.Errorf("замена приложения: %w", err)
	}

	_ = os.RemoveAll(backupApp)

	relaunch := exec.Command("/usr/bin/open", "-n", destApp)
	if err := relaunch.Start(); err != nil {
		return fmt.Errorf("перезапуск приложения: %w", err)
	}
	return nil
}
