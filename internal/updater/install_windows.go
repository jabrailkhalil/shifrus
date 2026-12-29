//go:build windows

package updater

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

func CleanupOldBinary() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	_ = os.Remove(exe + ".old")
}

func installVerifiedAsset(newExePath string, beforeReplace func()) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("определение пути приложения: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	dir := filepath.Dir(exe)
	stageFile, err := os.CreateTemp(dir, ".shifrus-new-*.exe")
	if err != nil {
		return fmt.Errorf("нет прав на запись в папку приложения: %w", err)
	}
	stagedPath := stageFile.Name()
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.Remove(stagedPath)
		}
	}()

	src, err := os.Open(newExePath)
	if err != nil {
		_ = stageFile.Close()
		return err
	}
	_, copyErr := io.Copy(stageFile, src)
	_ = src.Close()
	closeErr := stageFile.Close()
	if copyErr != nil {
		return fmt.Errorf("копирование обновления: %w", copyErr)
	}
	if closeErr != nil {
		return closeErr
	}

	if beforeReplace != nil {
		beforeReplace()
	}

	oldExe := exe + ".old"
	_ = os.Remove(oldExe)

	if err := os.Rename(exe, oldExe); err != nil {
		return fmt.Errorf("переименование текущей версии: %w", err)
	}

	if err := os.Rename(stagedPath, exe); err != nil {
		_ = os.Rename(oldExe, exe)
		return fmt.Errorf("установка новой версии: %w", err)
	}
	cleanupStage = false

	relaunch := exec.Command(exe)
	if err := relaunch.Start(); err != nil {
		return fmt.Errorf("перезапуск приложения: %w", err)
	}
	return nil
}
