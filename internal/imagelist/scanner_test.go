package imagelist

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rancher/rancher-assets/internal/logger"
)

func upstreamCatalogs(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	for _, name := range []string{"rancher-charts", "rancher-partner-charts", "rancher-rke2-charts"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.yaml"), []byte("entries: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestScanChartsWithoutPandaria(t *testing.T) {
	root := upstreamCatalogs(t)

	var logs bytes.Buffer
	original := logger.Default
	logger.Default = logger.New(&logs, &logs)
	t.Cleanup(func() { logger.Default = original })

	results, err := ScanCharts(ExportConfig{ChartsPath: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results["pandaria-catalog"] != nil || strings.Contains(logs.String(), "pandaria-catalog") {
		t.Fatalf("expected only the three upstream catalogs, got %v\n%s", results, logs.String())
	}
}

func TestExportPandariaCatalog(t *testing.T) {
	cfg := ExportConfig{ChartsPath: upstreamCatalogs(t), OutputDir: t.TempDir()}
	dir := filepath.Join(cfg.ChartsPath, "pandaria-catalog", "hash")
	if err := os.MkdirAll(filepath.Join(dir, "assets", "example"), 0o755); err != nil {
		t.Fatal(err)
	}
	const index = `entries:
  example:
    - name: example
      version: 1.0.0
      urls: [assets/example/example-1.0.0.tgz]
`
	if err := os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "assets", "example", "example-1.0.0.tgz")
	writeChartArchive(t, archive)

	results, err := ScanCharts(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("expected four catalogs, got %v", results)
	}
	if err = WriteImageLists(results, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(cfg.OutputDir, "pandaria-catalog-images.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), "cnrancher/example:v1.0.0\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func writeChartArchive(t *testing.T, path string) {
	t.Helper()

	const values = "image:\n  repository: cnrancher/example\n  tag: v1.0.0\n"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "example/values.yaml", Size: int64(len(values))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(values)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
