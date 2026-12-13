package api

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"leme/internal/platform/i18n"
	"leme/internal/podfiles"
)

// DownloadFromPod asks for a local folder, then copies a file or folder of
// the container into it (Path "" = user cancelled). Only reads the
// container, so it is allowed on read-only clusters.
func (a *ResourceAPI) DownloadFromPod(cluster string, t podfiles.Target, remote string) (podfiles.Result, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return podfiles.Result{}, err
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Downloads")
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = home
	}
	dest, err := runtime.OpenDirectoryDialog(a.d.Bus.Context(), runtime.OpenDialogOptions{
		Title:                i18n.T("Salvar em qual pasta?", "Save into which folder?"),
		DefaultDirectory:     dir,
		CanCreateDirectories: true,
	})
	if err != nil || dest == "" {
		return podfiles.Result{}, err
	}
	ctx, cancel := context.WithTimeout(s.Ctx(), 30*time.Minute)
	defer cancel()
	return podfiles.Download(ctx, s, t, remote, dest)
}

// UploadToPod asks for local files, then copies them into a folder of the
// container (Path "" = user cancelled).
func (a *ResourceAPI) UploadToPod(cluster string, t podfiles.Target, remoteDir string) (podfiles.Result, error) {
	if err := a.d.writable(cluster); err != nil {
		return podfiles.Result{}, err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return podfiles.Result{}, err
	}
	paths, err := runtime.OpenMultipleFilesDialog(a.d.Bus.Context(), runtime.OpenDialogOptions{
		Title: i18n.T("Arquivos para enviar ao container", "Files to send to the container"),
	})
	if err != nil || len(paths) == 0 {
		return podfiles.Result{}, err
	}
	ctx, cancel := context.WithTimeout(s.Ctx(), 30*time.Minute)
	defer cancel()
	return podfiles.Upload(ctx, s, t, paths, remoteDir)
}
