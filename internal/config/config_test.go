package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func build(branch string) BuildConfig {
	return BuildConfig{ChartsBranch: branch, PartnerBranch: "main", RKE2Branch: "main"}
}

// validConfig returns a config with one released line (2.16, with prod and dev)
// and the cluster repos and base images that Validate requires.
func validConfig() *Config {
	return &Config{
		ChartVersions: map[string]ChartVersionConfig{
			"2.16": {
				RancherBranch: "release/v2.16",
				Prod:          build("release-v2.16"),
				Dev:           build("dev-v2.16"),
			},
		},
		ClusterRepos: map[string]ClusterRepoConfig{
			"charts":  {URL: "https://git.rancher.io/charts", Path: "/charts"},
			"partner": {URL: "https://git.rancher.io/partner-charts", Path: "/partner"},
			"rke2":    {URL: "https://git.rancher.io/rke2-charts", Path: "/rke2"},
		},
		BaseImage: BaseImageConfig{BCIBaseVersion: "16.0", BCIMicroVersion: "16.0"},
	}
}

func TestValidate_ReleasedLine(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Fatalf("a line with prod and dev must be valid, got: %v", err)
	}
}

func TestValidate_PandariaRequiresRepoOnlyWhenEnabled(t *testing.T) {
	for _, channel := range []string{"dev", "prod"} {
		cfg := validConfig()
		line := cfg.ChartVersions["2.16"]
		if channel == "prod" {
			line.Prod.PandariaBranch = "release/v2.16"
		} else {
			line.Dev.PandariaBranch = "dev/v2.16"
		}
		cfg.ChartVersions["2.16"] = line

		requireMissing := func(want string) {
			t.Helper()
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), want+" is required") {
				t.Fatalf("%s: expected missing %s, got %v", channel, want, err)
			}
		}
		requireMissing("cluster-repos.pandaria")
		cfg.ClusterRepos["pandaria"] = ClusterRepoConfig{Path: "/pandaria"}
		requireMissing("cluster-repos.pandaria.url")
		const url = "https://github.com/cnrancher/pandaria-catalog"
		cfg.ClusterRepos["pandaria"] = ClusterRepoConfig{URL: url}
		requireMissing("cluster-repos.pandaria.path")
		cfg.ClusterRepos["pandaria"] = ClusterRepoConfig{URL: url, Path: "/pandaria"}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("%s: unexpected error: %v", channel, err)
		}
	}
}

// A line that is not released yet has no prod section: it is built as a dev
// image only, so that a change of a production branch does not release it.
func TestValidate_DevOnlyLine(t *testing.T) {
	cfg := validConfig()
	cfg.ChartVersions["2.17"] = ChartVersionConfig{
		RancherBranch: "main",
		Dev:           build("dev-v2.16"),
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("a line without prod must be valid, got: %v", err)
	}
}

// Leaving prod out is allowed, defining it halfway is not.
func TestValidate_ProdIncomplete(t *testing.T) {
	cfg := validConfig()
	cfg.ChartVersions["2.17"] = ChartVersionConfig{
		RancherBranch: "main",
		Prod:          BuildConfig{ChartsBranch: "release-v2.16"},
		Dev:           build("dev-v2.16"),
	}

	err := cfg.Validate()
	if err == nil {
		t.Fatal("a prod section with only charts-branch must be invalid")
	}
	if !strings.Contains(err.Error(), "prod.partner-branch is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Every line is built as dev, so dev is always required.
func TestValidate_DevRequired(t *testing.T) {
	cfg := validConfig()
	cfg.ChartVersions["2.17"] = ChartVersionConfig{
		RancherBranch: "main",
		Prod:          build("release-v2.16"),
	}

	err := cfg.Validate()
	if err == nil {
		t.Fatal("a line without dev must be invalid")
	}
	if !strings.Contains(err.Error(), "dev.charts-branch is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoad_DevOnlyLine(t *testing.T) {
	const yamlConfig = `
base-image:
  bci-base: "16.0"
  bci-micro: "16.0"
chart-versions:
  "2.17":
    rancher-branch: main
    dev:
      charts-branch: dev-v2.16
      partner-branch: main
      rke2-branch: main
cluster-repos:
  charts:
    url: https://git.rancher.io/charts
    path: /charts
  partner:
    url: https://git.rancher.io/partner-charts
    path: /partner
  rke2:
    url: https://git.rancher.io/rke2-charts
    path: /rke2
`
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yamlConfig), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("a config with a dev-only line must load, got: %v", err)
	}

	chartCfg, err := cfg.GetChartVersion("2.17")
	if err != nil {
		t.Fatal(err)
	}
	if chartCfg.Dev.ChartsBranch != "dev-v2.16" {
		t.Fatalf("dev charts-branch = %q, want dev-v2.16", chartCfg.Dev.ChartsBranch)
	}
}

func TestHasProd(t *testing.T) {
	cases := []struct {
		name string
		cfg  ChartVersionConfig
		want bool
	}{
		{"prod and dev", ChartVersionConfig{Prod: build("release-v2.16"), Dev: build("dev-v2.16")}, true},
		{"dev only", ChartVersionConfig{Dev: build("dev-v2.16")}, false},
		{"prod half defined", ChartVersionConfig{Prod: BuildConfig{ChartsBranch: "release-v2.16"}}, true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.HasProd(); got != c.want {
				t.Fatalf("HasProd() = %v, want %v", got, c.want)
			}
		})
	}
}
