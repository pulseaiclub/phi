// Package archive extracts release archives with path validation.
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Extract unpacks archive into dst. Supported formats are "tar.gz" and "zip".
func Extract(ctx context.Context, archive, format, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	switch format {
	case "tar.gz":
		return extractTarGz(ctx, archive, dst)
	case "zip":
		return extractZip(ctx, archive, dst)
	default:
		return fmt.Errorf("unknown archive format: %s", format)
	}
}

func targetPath(dst, name string) (string, error) {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' })
	if slices.Contains(parts, "..") {
		return "", errors.New("path contains a parent directory element")
	}
	if filepath.IsAbs(name) {
		return "", errors.New("absolute paths are not allowed")
	}
	root := filepath.Clean(dst)
	target := filepath.Clean(filepath.Join(root, name))
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("path escapes destination")
	}
	return target, nil
}

func extractTarGz(ctx context.Context, archivePath, dst string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open tar.gz %q failed: %w", archivePath, err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("create gzip reader failed: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read tar entry failed: %w", err)
		}
		target, err := targetPath(dst, header.Name)
		if err != nil {
			return fmt.Errorf("invalid tar path %q: %w", header.Name, err)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := extractDir(target); err != nil {
				return err
			}
		case tar.TypeReg:
			//nolint:gosec // G115: archive mode is retained for extracted files.
			if err := extractFile(ctx, target, os.FileMode(header.Mode), reader); err != nil {
				return err
			}
		}
	}
}

func extractDir(target string) error {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("create extracted dir %q failed: %w", target, err)
	}
	return nil
}

// extractFile writes one regular archive entry; the caller owns closing src.
func extractFile(ctx context.Context, target string, mode os.FileMode, src io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("create parent dir for %q failed: %w", target, err)
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return fmt.Errorf("create extracted file %q failed: %w", target, err)
	}
	//nolint:gosec // G110: release archives are downloaded from configured trusted sources.
	copyErr := copyContext(ctx, out, src)
	closeErr := out.Close()
	if copyErr != nil {
		return fmt.Errorf("write extracted file %q failed: %w", target, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close extracted file %q failed: %w", target, closeErr)
	}
	return nil
}

func copyContext(ctx context.Context, dst io.Writer, src io.Reader) error {
	buf := make([]byte, 32*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			written := 0
			for written < n {
				if err := ctx.Err(); err != nil {
					return err
				}
				count, writeErr := dst.Write(buf[written:n])
				written += count
				if writeErr != nil {
					return writeErr
				}
				if count == 0 {
					return io.ErrShortWrite
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return ctx.Err()
			}
			return readErr
		}
	}
}

func extractZip(ctx context.Context, archivePath, dst string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip %q failed: %w", archivePath, err)
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		target, err := targetPath(dst, entry.Name)
		if err != nil {
			return fmt.Errorf("invalid zip path %q: %w", entry.Name, err)
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsupported zip symlink entry: %q", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := extractDir(target); err != nil {
				return err
			}
			continue
		}
		src, err := entry.Open()
		if err != nil {
			return fmt.Errorf("open zip entry %q failed: %w", entry.Name, err)
		}
		if err := extractFile(ctx, target, entry.Mode(), src); err != nil {
			_ = src.Close()
			return err
		}
		if err := src.Close(); err != nil {
			return fmt.Errorf("close zip entry %q failed: %w", entry.Name, err)
		}
	}
	return nil
}
