package native

import (
	"context"
	"crypto/sha256"
	"fmt"
	"hash"
	"os/exec"
	"strings"

	"github.com/sagernet/sing-ffi/internal/project"
	E "github.com/sagernet/sing/common/exceptions"
)

func Inspect(ctx context.Context, job *project.Job, envs [][]string, h hash.Hash) error {
	group, ctx := NewGroup(ctx, len(job.Builds))
	const format = `{{.ImportPath}} {{.BuildID}} {{.Module}}{{range .CgoLDFLAGS}}{{printf "\n\t%s" .}}{{end}}`
	keys := make([][sha256.Size]byte, len(job.Builds))
	for i, build := range job.Builds {
		group.Go(func(procs string) error {
			args := []string{"list", "-deps", "-export", "-buildmode=" + job.BuildMode(), "-f", format}
			args = append(args, build.BuildFlags()...)
			cmd := exec.CommandContext(ctx, "go", append(args, ".")...)
			cmd.Dir = job.Dir
			cmd.Env = append(cmd.Environ(), envs[i]...)
			cmd.Env = append(cmd.Env, "GOMAXPROCS="+procs)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			output, err := cmd.Output()
			if err != nil {
				return E.Cause(err, "check ", build.Target, ": ", stderr.String())
			}
			keys[i] = sha256.Sum256(output)
			var flags []string
			for line := range strings.Lines(string(output)) {
				if flag, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "\t"); ok {
					flags = append(flags, flag)
				}
			}
			job.Builds[i].CgoLDFLAGS = flags
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	for i, key := range keys {
		fmt.Fprintln(h, envs[i])
		h.Write(key[:])
	}
	return nil
}
