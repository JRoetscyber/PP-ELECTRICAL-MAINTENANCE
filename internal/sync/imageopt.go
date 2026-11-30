package sync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register JPEG decoder
	_ "image/png"  // register PNG decoder
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/HugoSmits86/nativewebp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register WebP decoder

	"p3_website/internal/database"
)

const (
	// Longest edge of stored product images. Cards render ~170px tall, detail pages a bit larger.
	maxImageDim = 800
	// Refuse to decode absurdly large images (width*height) to protect memory.
	maxImagePixels = 40_000_000
)

var imageExts = []string{".webp", ".png", ".jpg", ".jpeg"}

// imageBaseName returns a stable, collision-resistant file name stem for a supplier image URL.
// Products sharing the same supplier image share one file, and a changed URL yields a new file.
func imageBaseName(srcURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(srcURL)))
	return "ke-" + hex.EncodeToString(sum[:8])
}

// optimizeImage downsizes to maxImageDim and re-encodes as lossless WebP.
// If the result is not smaller than the original bytes, the original is kept.
func optimizeImage(data []byte, origExt string) ([]byte, string) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxImagePixels {
		return data, origExt
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, origExt
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > maxImageDim || h > maxImageDim {
		scale := float64(maxImageDim) / float64(w)
		if h > w {
			scale = float64(maxImageDim) / float64(h)
		}
		nw, nh := int(float64(w)*scale), int(float64(h)*scale)
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
		dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
		img = dst
	}

	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, img, nil); err != nil || buf.Len() == 0 {
		return data, origExt
	}
	if buf.Len() >= len(data) {
		return data, origExt
	}
	return buf.Bytes(), ".webp"
}

func existingImageFile(base string) (string, bool) {
	for _, ext := range imageExts {
		p := filepath.Join(imageRelDir, base+ext)
		if info, err := os.Stat(p); err == nil && info.Size() > 0 {
			return p, true
		}
	}
	return "", false
}

func sourceExt(srcURL string) string {
	lower := strings.ToLower(srcURL)
	if i := strings.IndexAny(lower, "?#"); i >= 0 {
		lower = lower[:i]
	}
	switch ext := filepath.Ext(lower); ext {
	case ".webp", ".png", ".jpg", ".jpeg":
		return ext
	}
	return ".jpg"
}

// ensureProductImage downloads (once), optimizes and stores a supplier image in the uploads volume.
// It returns the public web path and whether a new file was downloaded.
func ensureProductImage(srcURL string, fetchFn func(string) (*http.Response, error)) (string, bool, error) {
	srcURL = strings.TrimSpace(srcURL)
	if srcURL == "" {
		return "", false, errors.New("empty image url")
	}

	base := imageBaseName(srcURL)
	if p, ok := existingImageFile(base); ok {
		return "/" + filepath.ToSlash(p), false, nil
	}

	resp, err := fetchFn(srcURL)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("image status %d", resp.StatusCode)
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); ct != "" && !strings.HasPrefix(ct, "image/") {
		return "", false, fmt.Errorf("unexpected content type %q", ct)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return "", false, err
	}
	if len(data) == 0 || len(data) > maxImageBytes {
		return "", false, errors.New("image empty or too large")
	}

	out, ext := optimizeImage(data, sourceExt(srcURL))

	diskPath := filepath.Clean(filepath.Join(imageRelDir, base+ext))
	absBase, _ := filepath.Abs(imageRelDir)
	absTarget, _ := filepath.Abs(diskPath)
	if !strings.HasPrefix(absTarget, absBase+string(filepath.Separator)) {
		return "", false, errors.New("invalid image path")
	}

	tmpPath := diskPath + ".tmp"
	// #nosec G306 -- public product images served from the uploads volume
	if err := os.WriteFile(tmpPath, out, 0o644); err != nil {
		return "", false, err
	}
	if err := os.Rename(tmpPath, diskPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", false, err
	}

	return "/" + filepath.ToSlash(diskPath), true, nil
}

// cleanupOrphanImages deletes cached Key Electrical images that no product references any more
// (e.g. replaced supplier photos or legacy file names) and returns the removed count and bytes kept.
func cleanupOrphanImages() (removed int, keptBytes int64) {
	rows, err := database.DB.Query(
		"SELECT DISTINCT image_path FROM products WHERE image_path LIKE '/uploads/products/keyelectric/%'",
	)
	if err != nil {
		return 0, 0
	}
	referenced := map[string]bool{}
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			referenced[filepath.Base(p)] = true
		}
	}
	_ = rows.Close()

	entries, err := os.ReadDir(imageRelDir)
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		info, infoErr := e.Info()
		if referenced[name] {
			if infoErr == nil {
				keptBytes += info.Size()
			}
			continue
		}
		// Only ever touch files this sync created
		if !strings.HasPrefix(name, "ke-") {
			continue
		}
		if err := os.Remove(filepath.Join(imageRelDir, name)); err == nil {
			removed++
		} else {
			log.Printf("Key Electrical cleanup: could not remove %s: %v", name, err)
		}
	}
	return removed, keptBytes
}
