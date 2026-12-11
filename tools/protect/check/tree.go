package check

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// ReadTree reads the protected files under dir: the four named files, everything under scripts/ and
// everything under tools/protect/. A directory that holds none is an error: a judge that sees nothing
// would pass anything.
func ReadTree(dir string) (tree Tree, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() {
		if closeErr := root.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close %s: %w", dir, closeErr)
		}
	}()
	tree = Tree{}
	for _, path := range []string{rulesPath, lintPath, makefilePath, pipelinePath} {
		data, readErr := root.ReadFile(path)
		if errors.Is(readErr, fs.ErrNotExist) {
			continue
		}
		if readErr != nil {
			return nil, fmt.Errorf("read %s: %w", path, readErr)
		}
		tree[path] = string(data)
	}
	for _, sub := range []string{strings.TrimSuffix(scriptPrefix, "/"), strings.TrimSuffix(judgePrefix, "/")} {
		if err := readDir(root, sub, tree); err != nil {
			return nil, err
		}
	}
	if len(tree) == 0 {
		return nil, fmt.Errorf("%s holds no protected file", dir)
	}
	return tree, nil
}

func readDir(root *os.Root, sub string, tree Tree) error {
	walkErr := fs.WalkDir(root.FS(), sub, func(rel string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		data, readErr := root.ReadFile(rel)
		if readErr != nil {
			return fmt.Errorf("read %s: %w", rel, readErr)
		}
		tree[rel] = string(data)
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("read %s: %w", sub, walkErr)
	}
	return nil
}
