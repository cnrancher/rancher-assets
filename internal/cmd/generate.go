//nolint:cyclop // Package average affected by Generate function's linear workflow
package cmd

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/rancher/rancher-assets/internal/config"
	"github.com/rancher/rancher-assets/internal/generator"
	"github.com/rancher/rancher-assets/internal/lockfile"
	"github.com/rancher/rancher-assets/internal/logger"
)

const (
	configPath       = "config.yaml"
	lockPath         = "lock.yaml"
	dockerfilesDir   = "dockerfiles"
	copyScriptPath   = "package/copy-charts.sh"
	prodTemplatePath = "internal/generator/tmpl/prod.tmpl"
	devTemplatePath  = "internal/generator/tmpl/dev.tmpl"
)

// Generate renders new Dockerfile and optionally updates remote repo refs
//
//nolint:cyclop // Linear workflow with proper error handling; breaking into smaller functions would reduce clarity
func Generate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("generate", flag.ExitOnError)
	update := fs.Bool("update", false, "Query upstream repos and update lock.yaml before generating")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("failed to parse command flags: %w", err)
	}

	logger.Info("Loading configuration...")

	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	lock, err := lockfile.Load(lockPath)
	if err != nil {
		return fmt.Errorf("failed to load lock file: %w", err)
	}

	if err = checkReleasedLinesKeepProd(cfg, lock); err != nil {
		return err
	}

	if !*update {
		if err = checkPandariaRefs(cfg, lock); err != nil {
			return err
		}
	}

	majors := cfg.ListChartMajors()
	sort.Strings(majors) // Consistent output order

	logger.Info("Found %d Rancher minor versions: %v", len(majors), majors)

	// Clean up stale Dockerfiles and lock entries for removed Rancher versions
	lockChanged, err := cleanStaleFilesAndLock(cfg, lock)
	if err != nil {
		return fmt.Errorf("failed to clean stale files: %w", err)
	}

	// Always compute file hashes for reproducibility (these are local files)
	logger.Info("\nComputing file hashes for reproducibility...")
	logger.StartProgress("  - copy-charts.sh: ")
	scriptHash, err := lockfile.ComputeFileHash(copyScriptPath)
	if err != nil {
		logger.CompleteProgress("FAILED (%v)", err)
		return fmt.Errorf("failed to compute copy script hash: %w", err)
	}
	logger.CompleteProgress("%s", scriptHash[:16]+"...")

	logger.StartProgress("  - prod.tmpl: ")
	prodHash, err := lockfile.ComputeFileHash(prodTemplatePath)
	if err != nil {
		logger.CompleteProgress("FAILED (%v)", err)
		return fmt.Errorf("failed to compute prod template hash: %w", err)
	}
	logger.CompleteProgress("%s", prodHash[:16]+"...")

	logger.StartProgress("  - dev.tmpl: ")
	devHash, err := lockfile.ComputeFileHash(devTemplatePath)
	if err != nil {
		logger.CompleteProgress("FAILED (%v)", err)
		return fmt.Errorf("failed to compute dev template hash: %w", err)
	}
	logger.CompleteProgress("%s", devHash[:16]+"...")

	if lock.CopyScriptHash != scriptHash {
		lock.CopyScriptHash = scriptHash
		lockChanged = true
	}
	if lock.TemplateHashes.ProdTemplate != prodHash {
		lock.TemplateHashes.ProdTemplate = prodHash
		lockChanged = true
	}
	if lock.TemplateHashes.DevTemplate != devHash {
		lock.TemplateHashes.DevTemplate = devHash
		lockChanged = true
	}

	// Check if base-image values changed
	if lock.BaseImage.BCIBase != cfg.BaseImage.BCIBaseVersion {
		lock.BaseImage.BCIBase = cfg.BaseImage.BCIBaseVersion
		lockChanged = true
	}
	if lock.BaseImage.BCIMicro != cfg.BaseImage.BCIMicroVersion {
		lock.BaseImage.BCIMicro = cfg.BaseImage.BCIMicroVersion
		lockChanged = true
	}

	if *update {
		for _, major := range majors {
			logger.Info("\nProcessing Rancher minor: %s", major)

			lock.EnsureChartVersion(major)

			logger.Info("  Querying upstream repositories...")
			chartCfg, err := cfg.GetChartVersion(major)
			if err != nil {
				return fmt.Errorf("failed to get chart version for %s: %w", major, err)
			}

			var prodRefs, devRefs lockfile.UpstreamRefsSet
			var chartsRef, partnerRef, rke2Ref lockfile.UpstreamRef

			// A line without a prod section has no prod refs (empty set)
			if chartCfg.HasProd() {
				logger.Info("    [prod]")
				logger.StartProgress("      - charts @ %s: ", chartCfg.Prod.ChartsBranch)
				chartsRef, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["charts"].URL, chartCfg.Prod.ChartsBranch)
				if err != nil {
					logger.CompleteProgress("FAILED (%v)", err)
					return fmt.Errorf("failed to query charts upstream: %w", err)
				}
				logger.CompleteProgress("%s", chartsRef.Commit[:8])
				prodRefs.Charts = chartsRef

				logger.StartProgress("      - partner @ %s: ", chartCfg.Prod.PartnerBranch)
				partnerRef, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["partner"].URL, chartCfg.Prod.PartnerBranch)
				if err != nil {
					logger.CompleteProgress("FAILED (%v)", err)
					return fmt.Errorf("failed to query partner upstream: %w", err)
				}
				logger.CompleteProgress("%s", partnerRef.Commit[:8])
				prodRefs.Partner = partnerRef

				logger.StartProgress("      - rke2 @ %s: ", chartCfg.Prod.RKE2Branch)
				rke2Ref, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["rke2"].URL, chartCfg.Prod.RKE2Branch)
				if err != nil {
					logger.CompleteProgress("FAILED (%v)", err)
					return fmt.Errorf("failed to query rke2 upstream: %w", err)
				}
				logger.CompleteProgress("%s", rke2Ref.Commit[:8])
				prodRefs.RKE2 = rke2Ref

				if branch := chartCfg.Prod.PandariaBranch; branch != "" {
					logger.StartProgress("      - pandaria @ %s: ", branch)
					prodRefs.Pandaria, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["pandaria"].URL, branch)
					if err != nil {
						logger.CompleteProgress("FAILED (%v)", err)
						return fmt.Errorf("failed to query pandaria upstream: %w", err)
					}
					logger.CompleteProgress("%.8s", prodRefs.Pandaria.Commit)
				}
			} else {
				logger.Info("    [prod] none, the line is built as dev only")
			}

			// Query DEV branches
			logger.Info("    [dev]")
			logger.StartProgress("      - charts @ %s: ", chartCfg.Dev.ChartsBranch)
			chartsRef, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["charts"].URL, chartCfg.Dev.ChartsBranch)
			if err != nil {
				logger.CompleteProgress("FAILED (%v)", err)
				return fmt.Errorf("failed to query charts upstream: %w", err)
			}
			logger.CompleteProgress("%s", chartsRef.Commit[:8])
			devRefs.Charts = chartsRef

			logger.StartProgress("      - partner @ %s: ", chartCfg.Dev.PartnerBranch)
			partnerRef, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["partner"].URL, chartCfg.Dev.PartnerBranch)
			if err != nil {
				logger.CompleteProgress("FAILED (%v)", err)
				return fmt.Errorf("failed to query partner upstream: %w", err)
			}
			logger.CompleteProgress("%s", partnerRef.Commit[:8])
			devRefs.Partner = partnerRef

			logger.StartProgress("      - rke2 @ %s: ", chartCfg.Dev.RKE2Branch)
			rke2Ref, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["rke2"].URL, chartCfg.Dev.RKE2Branch)
			if err != nil {
				logger.CompleteProgress("FAILED (%v)", err)
				return fmt.Errorf("failed to query rke2 upstream: %w", err)
			}
			logger.CompleteProgress("%s", rke2Ref.Commit[:8])
			devRefs.RKE2 = rke2Ref

			if branch := chartCfg.Dev.PandariaBranch; branch != "" {
				logger.StartProgress("      - pandaria @ %s: ", branch)
				devRefs.Pandaria, err = lockfile.QueryUpstreamRef(ctx, cfg.ClusterRepos["pandaria"].URL, branch)
				if err != nil {
					logger.CompleteProgress("FAILED (%v)", err)
					return fmt.Errorf("failed to query pandaria upstream: %w", err)
				}
				logger.CompleteProgress("%.8s", devRefs.Pandaria.Commit)
			}

			// Update lock file with both prod and dev refs
			refsChanged, err := lock.UpdateUpstreamRefs(major, prodRefs, devRefs)
			if err != nil {
				return fmt.Errorf("failed to update lock file: %w", err)
			}
			if refsChanged {
				lockChanged = true
			} else {
				logger.Info("    upstream refs unchanged")
			}
		}
	} else {
		logger.Info("\nUsing existing upstream refs (use --update to query remote repos)")
	}

	// Save lock file only if something changed
	if lockChanged {
		logger.Info("\nSaving lock file...")
		if err := lock.Save(lockPath); err != nil {
			return fmt.Errorf("failed to save lock file: %w", err)
		}
	} else {
		logger.Info("\nNo changes to lock file")
	}

	// Generate Dockerfiles for each Rancher minor
	logger.Info("\nGenerating Dockerfiles...")
	for _, major := range majors {
		logger.Info("  Generating Dockerfile.%s...", major)
		if err := generator.Generate(cfg, lock, major, dockerfilesDir); err != nil {
			return fmt.Errorf("failed to generate Dockerfile for %s: %w", major, err)
		}
	}

	logger.Success("\nGeneration complete!")
	logger.Info("\nGenerated files:")
	for _, major := range majors {
		if chartCfg, err := cfg.GetChartVersion(major); err == nil && chartCfg.HasProd() {
			logger.Info("  - dockerfiles/Dockerfile.%s", major)
		}
		logger.Info("  - dockerfiles/Dockerfile.%s-dev", major)
	}
	if lockChanged {
		logger.Info("  - %s (updated)", lockPath)
		logger.Info("\nReview changes with: git diff dockerfiles/ lock.yaml")
	} else {
		logger.Info("\nReview changes with: git diff dockerfiles/")
	}

	return nil
}

// Check manual pins before writing the lock or any Dockerfiles.
func checkPandariaRefs(cfg *config.Config, lock *lockfile.Lock) error {
	fullCommit := regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	for minor, line := range cfg.ChartVersions {
		refs := lock.ChartVersions[minor].UpstreamRefs
		for _, build := range []struct {
			name, branch string
			ref          lockfile.UpstreamRef
		}{
			{"prod", line.Prod.PandariaBranch, refs.Prod.Pandaria},
			{"dev", line.Dev.PandariaBranch, refs.Dev.Pandaria},
		} {
			if build.branch != "" && (build.ref.Branch != build.branch || !fullCommit.MatchString(build.ref.Commit)) {
				return fmt.Errorf("lock.yaml: %s %s pandaria requires branch %q and a full 40-character commit SHA", minor, build.name, build.branch)
			}
		}
	}
	return nil
}

// checkReleasedLinesKeepProd refuses a config in which a line that has prod refs
// in the lock has no prod section. The prod section is optional for a line that
// is not released yet, but once a line is released it cannot become dev-only: a
// typo or a wrong indentation of its prod section would otherwise drop its prod
// refs from the lock without any error. If the change is on purpose, the prod
// refs have to be removed from lock.yaml first.
func checkReleasedLinesKeepProd(cfg *config.Config, lock *lockfile.Lock) error {
	majors := cfg.ListRancherMinors()
	sort.Strings(majors)

	for _, major := range majors {
		if cfg.ChartVersions[major].HasProd() {
			continue
		}
		if lock.ChartVersions[major].UpstreamRefs.Prod != (lockfile.UpstreamRefsSet{}) {
			return fmt.Errorf(
				"chart version %s: lock.yaml has prod refs but config.yaml has no prod section: "+
					"a released line cannot become dev-only (if it is on purpose, remove its prod refs from lock.yaml first)",
				major,
			)
		}
	}

	return nil
}

func cleanStaleFilesAndLock(cfg *config.Config, lock *lockfile.Lock) (bool, error) {
	// Diff config and lock to find removed versions
	configMajors := make(map[string]bool)
	for major := range cfg.ChartVersions {
		configMajors[major] = true
	}

	var removedMajors []string
	for lockMajor := range lock.ChartVersions {
		if !configMajors[lockMajor] {
			removedMajors = append(removedMajors, lockMajor)
		}
	}

	if len(removedMajors) > 0 {
		logger.Info("\nDetected removed Rancher versions: %v", removedMajors)

		for _, major := range removedMajors {
			if err := archiveDockerfiles(major); err != nil {
				return false, fmt.Errorf("failed to archive Dockerfiles for %s: %w", major, err)
			}

			// Remove from lock file
			delete(lock.ChartVersions, major)
		}
		return true, nil
	}

	return false, nil
}

func archiveDockerfiles(version string) error {
	// Archive prod dockerfile
	prodFile := filepath.Join(dockerfilesDir, "Dockerfile."+version)
	// Archive dev dockerfile
	devFile := filepath.Join(dockerfilesDir, fmt.Sprintf("Dockerfile.%s-dev", version))

	// Move files to archived/ if they exist
	archiveDir := filepath.Join(dockerfilesDir, "archived")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return fmt.Errorf("failed to create archive directory: %w", err)
	}

	// Move prod file
	if _, err := os.Stat(prodFile); err == nil {
		archivePath := filepath.Join(archiveDir, "Dockerfile."+version)
		if err := os.Rename(prodFile, archivePath); err != nil {
			logger.Warn("Failed to move file to archive %s: %v", prodFile, err)
		} else {
			logger.Info("  Archived: %s", prodFile)
		}
	}

	// Move dev file
	if _, err := os.Stat(devFile); err == nil {
		archivePath := filepath.Join(archiveDir, fmt.Sprintf("Dockerfile.%s-dev", version))
		if err := os.Rename(devFile, archivePath); err != nil {
			logger.Warn("Failed to move file to archive %s: %v", devFile, err)
		} else {
			logger.Info("  Archived: %s", devFile)
		}
	}

	return nil
}
