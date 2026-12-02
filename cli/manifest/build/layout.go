package build

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tarantool/tt/sdk/v3/execfile"
	"github.com/tarantool/tt/v3/cli/manifest"
	"github.com/tarantool/tt/v3/cli/manifest/buildreg"
	"github.com/tarantool/tt/v3/cli/manifest/rocktree"
)

// isSharedObject reports whether a file is a native module, of Linux or of
// macOS, which goes to the lib subtree; every other kept file goes to share.
func isSharedObject(name string) bool {
	ext := filepath.Ext(name)

	return ext == ".so" || ext == ".dylib"
}

// filePerm / dirPerm are the modes for laid-out files and their parents. Source
// permissions are preserved when readable; these are the fallbacks.
const (
	filePerm os.FileMode = 0o644
	dirPerm  os.FileMode = 0o750
)

// layoutComponent copies one component's files into the package's stage under
// its namespace. Files are taken from the component's path, filtered by
// include/exclude (see fileFilter), and split by extension: .so into
// <stage>/lib/<namespace>/, everything else into <stage>/lua/<namespace>/,
// each keeping its path relative to the component root; the install of the
// package's rock deploys them to .rocks/lib/tarantool/<namespace>/ and
// .rocks/share/tarantool/<namespace>/, where Tarantool's require and
// box.schema.func look. An empty namespace yields a flat layout with no
// namespace segment.
//
// It returns the absolute destination paths it wrote, in deterministic walk
// order, so the caller can detect a component that laid down a file colliding
// with the generated _version.lua. backendExclude are the patterns the backend
// of the component has the layout leave out (newFileFilter).
func layoutComponent(
	stage, pkgName string, component manifest.Component, compAbsPath string,
	backendExclude []string,
) ([]string, error) {
	filter := newFileFilter(component, backendExclude)
	namespace := component.EffectiveNamespace(pkgName)

	var written []string

	walkErr := filepath.WalkDir(compAbsPath, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, relErr := relComponents(compAbsPath, path)
		if relErr != nil {
			return relErr
		}

		// The component root itself is never a candidate and never pruned.
		if len(rel) == 0 {
			return nil
		}

		if entry.IsDir() {
			if filter.pruneDir(rel) {
				return fs.SkipDir
			}

			return nil
		}

		if !entry.Type().IsRegular() || !filter.keepFile(rel) {
			return nil
		}

		dst := destPath(stage, namespace, rel)

		copyErr := copyFile(path, dst)
		if copyErr != nil {
			return fmt.Errorf("laying out %s: %w", filepath.Join(rel...), copyErr)
		}

		written = append(written, dst)

		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("component %q: %w", component.Path, walkErr)
	}

	return written, nil
}

// LaidOut is a file of the project the layout of a component takes into the
// stage of the product (Result.Layout).
type LaidOut struct {
	// Component is the name of the component whose layout takes the file.
	Component string
	// Source is the path of the file relative to the project root,
	// slash-separated, as git names it; that of a component outside the
	// project begins with ../.
	Source string
	// Dest is its path relative to the stage, slash-separated: under lua/ of
	// the stage, or lib/ for a native module, and the namespace of the
	// component (destPath).
	Dest string
}

// planLayout lists the files the layouts of components of proj take into a
// stage, in the order of components and of their walk, copying none
// (laidOutFiles, destPath): the files layoutComponents copies, as
// Result.Layout reports them.
func planLayout(
	proj project, components []string, backends *buildreg.Registry,
) ([]LaidOut, error) {
	var layout []LaidOut

	for _, name := range components {
		component := proj.man.Components[name]

		lays, exclude := sourceLayout(backends, component)
		if !lays {
			continue
		}

		compAbsPath := resolveDir(proj.dir, component.Path)

		files, err := laidOutFiles(component, compAbsPath, exclude)
		if err != nil {
			return nil, fmt.Errorf("component %q: %w", component.Path, err)
		}

		namespace := component.EffectiveNamespace(proj.man.Package.Name)

		for _, rel := range files {
			source, err := filepath.Rel(proj.dir,
				filepath.Join(compAbsPath, filepath.FromSlash(rel)))
			if err != nil {
				return nil, fmt.Errorf("component %q: relativizing %s: %w", component.Path,
					rel, err)
			}

			layout = append(layout, LaidOut{
				Component: name,
				Source:    filepath.ToSlash(source),
				Dest:      filepath.ToSlash(destPath("", namespace, strings.Split(rel, "/"))),
			})
		}
	}

	return layout, nil
}

// LayoutOf lists the files of paths, slash-separated paths relative to the
// project at projectDir, that the layouts of the components of product of
// man, of the backends of the registry backends, would take into a stage were
// they there, whether they are or not, in the order of the components and of
// paths: tt package pack plans by it the layout of the files a build makes,
// the files its output lists, which Result.Layout lists only when they are
// there - a pack of the source rock alone, which builds nothing, in a project
// that has not been built.
func LayoutOf(
	projectDir string, man *manifest.Manifest, product string, backends *buildreg.Registry,
	paths []string,
) []LaidOut {
	var layout []LaidOut

	for _, name := range man.EffectiveProducts()[product].Components {
		component := man.Components[name]

		lays, exclude := sourceLayout(backends, component)
		if !lays {
			continue
		}

		compAbsPath := resolveDir(projectDir, component.Path)
		filter := newFileFilter(component, exclude)
		namespace := component.EffectiveNamespace(man.Package.Name)

		for _, file := range paths {
			rel, err := relComponents(compAbsPath,
				filepath.Join(projectDir, filepath.FromSlash(file)))
			if err != nil || len(rel) == 0 || rel[0] == ".." || !filter.takes(rel) {
				continue
			}

			layout = append(layout, LaidOut{
				Component: name, Source: file,
				Dest: filepath.ToSlash(destPath("", namespace, rel)),
			})
		}
	}

	return layout
}

// relComponents returns path split into slash-separated components relative to
// root. The component root itself yields an empty slice.
func relComponents(root, path string) ([]string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, fmt.Errorf("relativizing %q: %w", path, err)
	}

	if rel == "." {
		return nil, nil
	}

	return strings.Split(filepath.ToSlash(rel), "/"), nil
}

// destPath builds the absolute destination for a kept file: the lua or lib
// directory of the stage (by .so extension), the namespace segment when
// non-empty, then the file's path relative to the component root.
func destPath(stage, namespace string, rel []string) string {
	sub := rocktree.StageLua
	if isSharedObject(rel[len(rel)-1]) {
		sub = rocktree.StageLib
	}

	parts := []string{stage, sub}
	if namespace != "" {
		parts = append(parts, namespace)
	}

	parts = append(parts, rel...)

	return filepath.Join(parts...)
}

// copyFile copies src to dst, creating dst's parent directory and preserving
// the source's permission bits (falling back to filePerm when unreadable).
func copyFile(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}

	defer func() { _ = srcFile.Close() }()

	mode := filePerm

	info, statErr := srcFile.Stat()
	if statErr == nil && info.Mode().Perm() != 0 {
		mode = info.Mode().Perm()
	}

	mkErr := os.MkdirAll(filepath.Dir(dst), dirPerm)
	if mkErr != nil {
		return fmt.Errorf("create destination dir: %w", mkErr)
	}

	err = execfile.Write(dst, srcFile, mode)
	if err != nil {
		return fmt.Errorf("copy to destination: %w", err)
	}

	return nil
}
