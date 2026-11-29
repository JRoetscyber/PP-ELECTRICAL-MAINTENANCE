package handlers

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

const (
	maxImageUploadSize = 5 << 20 // 5 MB
	maxImageDimension  = 1600
)

var allowedImageTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

func decodeUploadedImage(data []byte, mimeType string) (image.Image, error) {
	r := bytes.NewReader(data)
	switch mimeType {
	case "image/jpeg":
		return jpeg.Decode(r)
	case "image/png":
		return png.Decode(r)
	case "image/webp":
		return webp.Decode(r)
	default:
		return nil, fmt.Errorf("unsupported image type %q", mimeType)
	}
}

func downscaleIfNeeded(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxDim && h <= maxDim {
		return src
	}
	var newW, newH int
	if w >= h {
		newW = maxDim
		newH = (h * maxDim) / w
	} else {
		newH = maxDim
		newW = (w * maxDim) / h
	}
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, newW, newH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

// SaveUploadedImage validates an uploaded image (JPEG, PNG, WebP, max 5MB),
// downscales oversized dimensions (>1600px), converts it to WebP under
// uploads/<subDir>/, and returns its public URL path (e.g. "/uploads/products/abc.webp").
// If no file was provided for fieldName, it returns "", nil.
func SaveUploadedImage(r *http.Request, fieldName, subDir string) (string, error) {
	if r.MultipartForm == nil {
		r.Body = http.MaxBytesReader(nil, r.Body, 2*maxImageUploadSize+(1<<20))
		// #nosec G120 -- request body is bounded above by http.MaxBytesReader
		if err := r.ParseMultipartForm(maxImageUploadSize); err != nil {
			if errors.Is(err, http.ErrNotMultipart) {
				return "", nil
			}
			return "", fmt.Errorf("failed to parse multipart form: %w", err)
		}
	}

	file, header, err := r.FormFile(fieldName)
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return "", nil
		}
		return "", err
	}
	defer file.Close()

	if header.Size > maxImageUploadSize {
		return "", fmt.Errorf("image exceeds maximum allowed size of 5MB")
	}

	data, err := io.ReadAll(io.LimitReader(file, maxImageUploadSize+1))
	if err != nil {
		return "", fmt.Errorf("failed to read uploaded image: %w", err)
	}
	if int64(len(data)) > maxImageUploadSize {
		return "", fmt.Errorf("image exceeds maximum allowed size of 5MB")
	}

	mimeType := http.DetectContentType(data)
	if !allowedImageTypes[mimeType] {
		return "", fmt.Errorf("unsupported image type %q: only JPEG, PNG, and WebP are allowed", mimeType)
	}

	img, err := decodeUploadedImage(data, mimeType)
	if err != nil {
		return "", fmt.Errorf("invalid or corrupted image file: %w", err)
	}
	img = downscaleIfNeeded(img, maxImageDimension)

	cleanSubDir := filepath.Base(filepath.Clean(subDir))
	if cleanSubDir == "" || cleanSubDir == "." || cleanSubDir == ".." {
		return "", fmt.Errorf("invalid upload subdirectory")
	}

	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate filename: %w", err)
	}
	filename := hex.EncodeToString(buf) + ".webp"

	dir := filepath.Join("uploads", cleanSubDir)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return "", fmt.Errorf("failed to create upload directory: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("failed to open upload directory: %w", err)
	}
	defer root.Close()

	dst, err := root.OpenFile(filename, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", fmt.Errorf("failed to create image file: %w", err)
	}
	defer dst.Close()

	if err := nativewebp.Encode(dst, img, nil); err != nil {
		return "", fmt.Errorf("failed to encode image as WebP: %w", err)
	}

	return "/uploads/" + cleanSubDir + "/" + filename, nil
}
