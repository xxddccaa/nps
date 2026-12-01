package install

import (
	"ehang.io/nps/lib/common"
	"fmt"
	"os"
	"path/filepath"
)

var currentExecutable = os.Executable

func replaceCurrentExecutable(sourcePath, binary string) error {
	executable, err := currentExecutable()
	if err != nil {
		return err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return fmt.Errorf("resolve running executable: %w", err)
	}
	name := binary
	if common.IsWindows() {
		name += ".exe"
	}
	source, err := findBinInDir(sourcePath, name)
	if err != nil {
		return err
	}
	return replaceExecutable(source, executable)
}
