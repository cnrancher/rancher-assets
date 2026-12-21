package generator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rancher/rancher-assets/internal/config"
	"github.com/rancher/rancher-assets/internal/lockfile"
)

func build(branch string) config.BuildConfig {
	return config.BuildConfig{ChartsBranch: branch, PartnerBranch: "main", RKE2Branch: "main"}
}

func ref(branch, commit string) lockfile.UpstreamRef {
	at := time.Date(2026, 12, 10, 14, 48, 44, 0, time.UTC)
	return lockfile.UpstreamRef{FetchedAt: &at, Branch: branch, Commit: commit}
}

func refs(branch, commit string) lockfile.UpstreamRefsSet {
	return lockfile.UpstreamRefsSet{
		Charts:  ref(branch, commit),
		Partner: ref("main", "partner-"+commit),
		RKE2:    ref("main", "rke2-"+commit),
	}
}

// fixture has a released line (2.16, prod and dev) and a line that is not
// released yet (2.17, dev only).
func fixture() (*config.Config, *lockfile.Lock) {
	cfg := &config.Config{
		ChartVersions: map[string]config.ChartVersionConfig{
			"2.16": {RancherBranch: "release/v2.16", Prod: build("release-v2.16"), Dev: build("dev-v2.16")},
			"2.17": {RancherBranch: "main", Dev: build("dev-v2.16")},
		},
		ClusterRepos: map[string]config.ClusterRepoConfig{
			"charts":  {URL: "https://git.rancher.io/charts", Path: "/var/lib/rancher-data/local-catalogs/v2/rancher-charts/hash"},
			"partner": {URL: "https://git.rancher.io/partner-charts", Path: "/var/lib/rancher-data/local-catalogs/v2/rancher-partner-charts/hash"},
			"rke2":    {URL: "https://git.rancher.io/rke2-charts", Path: "/var/lib/rancher-data/local-catalogs/v2/rancher-rke2-charts/hash"},
		},
		BaseImage: config.BaseImageConfig{BCIBaseVersion: "16.0", BCIMicroVersion: "16.0"},
	}
	lock := &lockfile.Lock{ChartVersions: map[string]lockfile.ChartVersionLock{
		"2.16": {UpstreamRefs: lockfile.UpstreamRefsByBuild{Prod: refs("release-v2.16", "prod216"), Dev: refs("dev-v2.16", "dev216")}},
		"2.17": {UpstreamRefs: lockfile.UpstreamRefsByBuild{Dev: refs("dev-v2.16", "dev217")}},
	}}
	return cfg, lock
}

func exists(t *testing.T, path string) bool {
	t.Helper()

	_, err := os.Stat(path)
	if err == nil {
		return true
	}
	if os.IsNotExist(err) {
		return false
	}
	t.Fatal(err)
	return false
}

func TestGenerate_ReleasedLineWritesProdAndDev(t *testing.T) {
	cfg, lock := fixture()
	dir := t.TempDir()

	if err := Generate(cfg, lock, "2.16", dir); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"Dockerfile.2.16", "Dockerfile.2.16-dev"} {
		if !exists(t, filepath.Join(dir, name)) {
			t.Fatalf("%s must be generated", name)
		}
	}
}

func TestGenerate_DevOnlyLineWritesOnlyDev(t *testing.T) {
	cfg, lock := fixture()
	dir := t.TempDir()

	if err := Generate(cfg, lock, "2.17", dir); err != nil {
		t.Fatal(err)
	}

	if exists(t, filepath.Join(dir, "Dockerfile.2.17")) {
		t.Fatal("a line without prod must not have a prod Dockerfile")
	}

	dev, err := os.ReadFile(filepath.Join(dir, "Dockerfile.2.17-dev"))
	if err != nil {
		t.Fatalf("Dockerfile.2.17-dev must be generated: %v", err)
	}
	for _, want := range []string{"dev217", "CHART_BRANCH=dev-v2.16"} {
		if !strings.Contains(string(dev), want) {
			t.Fatalf("Dockerfile.2.17-dev must contain %q:\n%s", want, dev)
		}
	}
}

func TestGenerate_OptionalPandariaCatalog(t *testing.T) {
	cfg, lock := fixture()
	dir := t.TempDir()
	repo := config.ClusterRepoConfig{
		URL:  "https://github.com/cnrancher/pandaria-catalog",
		Path: "/var/lib/rancher-data/local-catalogs/v2/pandaria-catalog/hash",
	}
	cfg.ClusterRepos["pandaria"] = repo
	prod := ref("release/v2.16", strings.Repeat("a", 40))
	dev := ref("dev/v2.16", strings.Repeat("b", 40))
	line := cfg.ChartVersions["2.16"]
	line.Prod.PandariaBranch = prod.Branch
	line.Dev.PandariaBranch = dev.Branch
	cfg.ChartVersions["2.16"] = line
	locked := lock.ChartVersions["2.16"]
	locked.UpstreamRefs.Prod.Pandaria = prod
	locked.UpstreamRefs.Dev.Pandaria = dev
	lock.ChartVersions["2.16"] = locked

	for _, minor := range []string{"2.16", "2.17"} {
		if err := Generate(cfg, lock, minor, dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		want lockfile.UpstreamRef
	}{
		{"Dockerfile.2.16", prod},
		{"Dockerfile.2.16-dev", dev},
		{"Dockerfile.2.17-dev", lockfile.UpstreamRef{}},
	} {
		data, err := os.ReadFile(filepath.Join(dir, tc.name))
		if err != nil {
			t.Fatal(err)
		}
		content := string(data)
		if tc.want.Branch == "" {
			if strings.Contains(strings.ToLower(content), "pandaria") {
				t.Errorf("%s includes an unconfigured Pandaria catalog", tc.name)
			}
			continue
		}
		for _, fragment := range []string{
			"FROM --platform=$BUILDPLATFORM builder AS pandaria-catalog",
			"git init " + repo.Path,
			"git remote add origin " + repo.URL,
			"git fetch --depth 1 origin " + tc.want.Commit,
			"COPY --from=pandaria-catalog " + repo.Path + " " + repo.Path,
			"ENV PANDARIA_BRANCH=" + tc.want.Branch,
			"PANDARIA_COMMIT=" + tc.want.Commit,
			`"io.rancher.pandaria.branch"=` + tc.want.Branch,
			`"io.rancher.pandaria.commit"=` + tc.want.Commit,
		} {
			if !strings.Contains(content, fragment) {
				t.Errorf("%s missing %q", tc.name, fragment)
			}
		}
	}
}
