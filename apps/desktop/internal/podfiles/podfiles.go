// Package podfiles copies files between this computer and a container, the
// way `kubectl cp` does: tar on both ends over an exec stream. The container
// needs a tar binary (busybox's is enough).
//
// What comes out of a container is untrusted: extraction only writes regular
// files and directories inside a fresh destination folder, skips links and
// devices, and caps the total size and number of entries.
package podfiles

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"

	"leme/internal/cluster"
	"leme/internal/platform/i18n"
)

// Limits for a download. Generous for config files, dumps and logs, small
// enough that a runaway container cannot fill the disk.
const (
	MaxBytes   int64 = 2 << 30
	MaxEntries       = 20000
)

// Result of a transfer. Path is the local folder or file created (download)
// or the remote folder written to (upload).
type Result struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// Target is one container.
type Target struct {
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	Container string `json:"container"`
}

// run executes cmd in the container without a TTY. stderr is kept (bounded)
// to explain failures such as "tar: not found".
func run(ctx context.Context, s *cluster.Session, t Target, cmd []string, stdin io.Reader, stdout io.Writer) error {
	req := s.Kube.CoreV1().RESTClient().Post().
		Resource("pods").Namespace(t.Namespace).Name(t.Pod).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: t.Container, Command: cmd,
			Stdin: stdin != nil, Stdout: true, Stderr: true,
		}, scheme.ParameterCodec)
	spdy, err := remotecommand.NewSPDYExecutor(s.Config, "POST", req.URL())
	if err != nil {
		return err
	}
	ws, err := remotecommand.NewWebSocketExecutor(s.Config, "GET", req.URL().String())
	if err != nil {
		return err
	}
	exec, err := remotecommand.NewFallbackExecutor(ws, spdy, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	})
	if err != nil {
		return err
	}
	stderr := &limitedBuffer{max: 4 << 10}
	err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: stdout, Stderr: stderr})
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			if strings.Contains(msg, "tar: not found") || strings.Contains(msg, "executable file not found") {
				return errors.New(i18n.T("o container não tem o comando tar, necessário para copiar arquivos", "the container has no tar command, which is needed to copy files"))
			}
			return fmt.Errorf("%s", msg)
		}
	}
	return err
}

type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// remoteParts splits a remote path into the folder for `tar -C` and the
// entry to archive, prefixed with "./" so a name starting with "-" is never
// read as an option.
func remoteParts(remote string) (dir, base string, err error) {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return "", "", errors.New(i18n.T("informe o caminho no container", "enter the path in the container"))
	}
	if !strings.HasPrefix(remote, "/") {
		return "", "", errors.New(i18n.T("use um caminho absoluto no container (começando com /)", "use an absolute path in the container (starting with /)"))
	}
	clean := path.Clean(remote)
	if clean == "/" {
		return "", "", errors.New(i18n.T("escolha um arquivo ou pasta, não a raiz do container", "choose a file or folder, not the container's root"))
	}
	return path.Dir(clean), "./" + path.Base(clean), nil
}

// Download copies a file or folder from the container into a new entry under
// destDir (named like the remote one, with " (2)" etc. if taken).
func Download(ctx context.Context, s *cluster.Session, t Target, remote, destDir string) (Result, error) {
	dir, base, err := remoteParts(remote)
	if err != nil {
		return Result{}, err
	}
	pr, pw := io.Pipe()
	errc := make(chan error, 1)
	go func() {
		err := run(ctx, s, t, []string{"tar", "cf", "-", "-C", dir, base}, nil, pw)
		_ = pw.CloseWithError(err)
		errc <- err
	}()
	res, xerr := Extract(pr, destDir, path.Base(base))
	_ = pr.CloseWithError(xerr) // stop the remote side if extraction gave up
	if rerr := <-errc; rerr != nil && xerr == nil {
		xerr = rerr
	}
	if xerr != nil && res.Path != "" {
		_ = os.RemoveAll(res.Path) // no half-copied folders left behind
		res.Path = ""
	}
	return res, xerr
}

// Extract unpacks a tar stream whose entries all live under top (as written
// by `tar cf - -C dir ./top`) into a new, unused name under destDir.
func Extract(r io.Reader, destDir, top string) (Result, error) {
	if top == "" || top == "." || top == ".." || strings.ContainsAny(top, `/\`) {
		return Result{}, fmt.Errorf("invalid name %q", top)
	}
	root, err := freeName(destDir, top)
	if err != nil {
		return Result{}, err
	}
	res := Result{}
	tr := tar.NewReader(r)
	entries := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return res, err
		}
		if entries++; entries > MaxEntries {
			return res, fmt.Errorf(i18n.T("mais de %d arquivos: copie uma pasta menor", "more than %d files: copy a smaller folder"), MaxEntries)
		}
		rel, ok := relName(h.Name, top)
		if !ok {
			continue // outside the requested entry, absolute or with "..": ignored
		}
		target := filepath.Join(root, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return res, err
			}
			if res.Path == "" {
				res.Path = root
			}
		case tar.TypeReg:
			if res.Bytes+h.Size > MaxBytes {
				return res, fmt.Errorf(i18n.T("mais de %d GiB: copie menos arquivos", "more than %d GiB: copy fewer files"), MaxBytes>>30)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return res, err
			}
			if res.Path == "" {
				res.Path = root
			}
			n, err := writeFile(target, tr, h.FileInfo().Mode().Perm())
			res.Bytes += n
			if err != nil {
				return res, err
			}
			res.Files++
		default:
			// links, devices, fifos: skipped (a link could point outside the folder)
		}
	}
	if res.Path == "" {
		return res, errors.New(i18n.T("nada foi copiado: confira o caminho no container", "nothing was copied: check the path in the container"))
	}
	return res, nil
}

// relName maps an archive name ("./top/a/b") to its path under top ("a/b",
// or "" for top itself). false for anything that would land elsewhere.
func relName(name, top string) (string, bool) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name == top {
		return "", true
	}
	rest, ok := strings.CutPrefix(name, top+"/")
	if !ok || rest == "" {
		return "", false
	}
	for _, p := range strings.Split(rest, "/") {
		if p == ".." || p == "." || p == "" {
			return "", false
		}
	}
	return rest, true
}

// writeFile creates a new file (never follows or replaces an existing one).
func writeFile(target string, r io.Reader, perm fs.FileMode) (int64, error) {
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm&0o755|0o600)
	if err != nil {
		return 0, err
	}
	n, werr := io.Copy(f, r)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return n, werr
}

// freeName returns destDir/name, or "name (2)", "name (3)"... if taken.
func freeName(destDir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" { // ".bashrc"
		stem, ext = name, ""
	}
	for i := 1; i < 1000; i++ {
		p := filepath.Join(destDir, name)
		if i > 1 {
			p = filepath.Join(destDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
			return p, nil
		}
	}
	return "", fmt.Errorf("no free name for %s in %s", name, destDir)
}

// Upload sends local files into remoteDir (which must exist), keeping their
// names. Folders among paths are sent with their contents; links are skipped.
func Upload(ctx context.Context, s *cluster.Session, t Target, paths []string, remoteDir string) (Result, error) {
	remoteDir = strings.TrimSpace(remoteDir)
	if !strings.HasPrefix(remoteDir, "/") {
		return Result{}, errors.New(i18n.T("use um caminho absoluto no container (começando com /)", "use an absolute path in the container (starting with /)"))
	}
	pr, pw := io.Pipe()
	resc := make(chan Result, 1)
	go func() {
		res, err := Pack(pw, paths)
		_ = pw.CloseWithError(err)
		resc <- res
	}()
	// -m: don't restore modification times (clock skew warnings); no -p.
	err := run(ctx, s, t, []string{"tar", "xmf", "-", "-C", path.Clean(remoteDir)}, pr, io.Discard)
	_ = pr.CloseWithError(err)
	res := <-resc
	res.Path = path.Clean(remoteDir)
	return res, err
}

// Pack writes paths (files or folders) as a tar stream, each under its own
// base name.
func Pack(w io.Writer, paths []string) (Result, error) {
	res := Result{}
	tw := tar.NewWriter(w)
	for _, p := range paths {
		base := filepath.Dir(p)
		err := filepath.WalkDir(p, func(fp string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 || !(d.IsDir() || d.Type().IsRegular()) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(base, fp)
			if err != nil {
				return err
			}
			h, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			h.Name = filepath.ToSlash(rel)
			h.Uname, h.Gname, h.Uid, h.Gid = "", "", 0, 0
			if d.IsDir() {
				h.Name += "/"
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			f, err := os.Open(fp)
			if err != nil {
				return err
			}
			n, err := io.Copy(tw, f)
			_ = f.Close()
			res.Bytes += n
			res.Files++
			return err
		})
		if err != nil {
			return res, err
		}
	}
	return res, tw.Close()
}
