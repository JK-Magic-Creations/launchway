package check

import (
	"fmt"
	"io/fs"
	"os"
)

// ReadTree reads the protected files under dir. A directory that holds none is an error: a judge
// that sees nothing would pass anything.
func ReadTree(dir string) (tree Tree, err error) {
	tree = Tree{}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() {
		if closeErr := root.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close %s: %w", dir, closeErr)
		}
	}()
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == ".git" || rel == ".worktrees" || rel == ".cache" || rel == "bin" {
				return fs.SkipDir
			}
			return nil
		}
		if !IsProtected(rel) {
			return nil
		}
		data, readErr := root.ReadFile(rel)
		if readErr != nil {
			return fmt.Errorf("read %s: %w", rel, readErr)
		}
		tree[rel] = string(data)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	if len(tree) == 0 {
		return nil, fmt.Errorf("%s holds no protected file", dir)
	}
	return tree, nil
}
