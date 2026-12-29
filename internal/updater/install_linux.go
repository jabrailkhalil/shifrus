//go:build linux

package updater

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

func CleanupOldBinary() {}

func installVerifiedAsset(tarGzPath string, beforeReplace func()) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("определение пути приложения: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	dir := filepath.Dir(exe)
	stageFile, err := os.CreateTemp(dir, ".shifrus-new-*")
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

	if err := extractBinaryFromTarGz(tarGzPath, stageFile); err != nil {
		_ = stageFile.Close()
		return err
	}
	if err := stageFile.Chmod(0o755); err != nil {
		_ = stageFile.Close()
		return err
	}
	if err := stageFile.Close(); err != nil {
		return err
	}

	if beforeReplace != nil {
		beforeReplace()
	}

	if err := os.Rename(stagedPath, exe); err != nil {
		return fmt.Errorf("замена бинарника: %w", err)
	}
	cleanupStage = false

	relaunch := exec.Command(exe)
	if err := relaunch.Start(); err != nil {
		return fmt.Errorf("перезапуск приложения: %w", err)
	}
	return nil
}

func extractBinaryFromTarGz(tarGzPath string, dst io.Writer) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("чтение архива обновления: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("чтение tar архива: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) == "shifrus" {
			if _, err := io.Copy(dst, io.LimitReader(tr, maxAssetBytes)); err != nil {
				return fmt.Errorf("распаковка бинарника: %w", err)
			}
			return nil
		}
	}
	return errors.New("в архиве обновления не найден файл shifrus")
}
