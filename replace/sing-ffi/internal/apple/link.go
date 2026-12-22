package apple

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	E "github.com/sagernet/sing/common/exceptions"
)

func linkDependencies(ctx context.Context, dir, archive, cpu string, flags []string) ([]string, error) {
	var links, archives []string
	var framework bool
	for _, flag := range flags {
		switch {
		case framework:
			links = append(links, fmt.Sprintf("link framework %q", flag))
		case strings.HasPrefix(flag, "-l") && len(flag) > 2:
			links = append(links, fmt.Sprintf("link %q", flag[2:]))
		case !strings.HasPrefix(flag, "-") && strings.HasSuffix(flag, ".a") && !slices.Contains(archives, flag):
			archives = append(archives, flag)
		}
		framework = flag == "-framework"
	}
	if len(archives) == 0 {
		return links, nil
	}

	merged := filepath.Join(filepath.Dir(archive), "merged.a")
	args := []string{"libtool", "-static", "-arch_only", cpu, "-o", merged, archive}
	merge := exec.CommandContext(ctx, "xcrun", append(args, archives...)...)
	merge.Dir = dir
	merge.Env = append(merge.Environ(), "ZERO_AR_DATE=1")
	if log, err := merge.CombinedOutput(); err != nil {
		return nil, E.Cause(err, "merge static libraries: ", string(log))
	}
	return links, os.Rename(merged, archive)
}
