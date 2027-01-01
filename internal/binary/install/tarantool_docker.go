package install

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	cp "github.com/otiai10/copy"
	"github.com/tarantool/tt/v3/cli/docker"
	"github.com/tarantool/tt/v3/cli/templates"
	"github.com/tarantool/tt/v3/internal/binary"
)

const (
	dockerfileMode     = 0o664
	dockerLocalRepoDir = "/tt_distfiles"
)

//go:embed templates/Dockerfile.tnt.build
var tarantoolBuildDockerfile []byte

// buildDockerfile renders the Dockerfile of the image Tarantool is built in.
// The build runs as the process does, so the directories it writes are given
// to the uid of the process, which the user database need not know.
func buildDockerfile() (string, error) {
	return templates.NewDefaultEngine().RenderText(string(tarantoolBuildDockerfile),
		map[string]string{"uid": strconv.Itoa(os.Getuid())})
}

func installTarantoolInDocker(tntVersion, artifactRoot string, installCtx InstallCtx) error {
	tmpDir, err := os.MkdirTemp("", "docker_build_ctx")
	if err != nil {
		return fmt.Errorf("failed to create a temporary directory: %w", err)
	}

	binary.RemoveOnInterrupt(tmpDir)

	defer func() {
		_ = os.RemoveAll(tmpDir)
	}()

	dockerfileText, err := buildDockerfile()
	if err != nil {
		return err
	}

	// Write docker file (rw-rw-r-- permissions).
	err = os.WriteFile(filepath.Join(tmpDir, "Dockerfile"), []byte(dockerfileText),
		dockerfileMode)
	if err != nil {
		return fmt.Errorf("failed to write Dockerfile: %w", err)
	}

	// Copy tt executable.
	currentExecutable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get tt executable path: %w", err)
	}

	err = copyTtExecutable(currentExecutable, filepath.Join(tmpDir, "tt"))
	if err != nil {
		return err
	}

	dockerRunOptions := tarantoolDockerRunOptions(tmpDir, tntVersion, artifactRoot,
		installCtx)

	return docker.RunContainer(dockerRunOptions, os.Stdout)
}

// copyTtExecutable copies the tt executable into the build context. The path
// may be a symlink (macOS returns the path it was run by), and a copied symlink
// points at a host path that does not exist in the container, so it is resolved
// first and the file itself is copied.
func copyTtExecutable(executable, dst string) error {
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return fmt.Errorf("failed to resolve tt executable path: %w", err)
	}

	err = cp.Copy(resolved, dst)
	if err != nil {
		return fmt.Errorf("failed to copy tt executable: %w", err)
	}

	return nil
}

// tarantoolDockerRunOptions mounts the selected scope's versions without sharing active links.
func tarantoolDockerRunOptions(tmpDir, tntVersion, artifactRoot string,
	installCtx InstallCtx,
) docker.RunOptions {
	// Generate install command line for tt in container.
	// The container builds in its project scope. Only the versions directory is shared;
	// the host selects the active version using paths in the requested installation scope.
	tntInstallCommandLine := []string{"./tt", "binary", "--scope", binary.ScopeProject.String()}
	if installCtx.Verbose {
		tntInstallCommandLine = append(tntInstallCommandLine, "-V")
	}

	// The host already decided to build this version, including checking for master updates.
	tntInstallCommandLine = append(tntInstallCommandLine, "install", "-f",
		binary.ProgramCe.Exec(), tntVersion, "--reinstall", "--source-build")

	binds := []string{
		fmt.Sprintf("%s:%s", filepath.Join(artifactRoot, binary.VersionsDirName),
			filepath.Join("/work", ".tarantool", binary.VersionsDirName)),
	}

	if installCtx.LocalRepo != "" {
		tntInstallCommandLine = append(tntInstallCommandLine, "--local-repo", dockerLocalRepoDir)
		binds = append(binds, fmt.Sprintf("%s:%s", installCtx.LocalRepo, dockerLocalRepoDir))
	}

	if installCtx.Dynamic {
		tntInstallCommandLine = append(tntInstallCommandLine, "--dynamic")
	}

	return docker.RunOptions{
		BuildCtxDir: tmpDir,
		ImageTag:    "ubuntu:tt_tarantool_build",
		Command:     tntInstallCommandLine,
		Binds:       binds,
		Verbose:     installCtx.Verbose,
	}
}
