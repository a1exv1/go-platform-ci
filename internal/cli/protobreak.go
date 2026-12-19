package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/protobreak"
)

type workGit struct{ ctx context.Context }

func (g workGit) out(args ...string) (string, error) {
	b, err := gitRun(g.ctx, nil, args...)
	return strings.TrimSpace(string(b)), err
}

func (g workGit) Prefix() (string, error) { return g.out("rev-parse", "--show-prefix") }
func (g workGit) CdUp() (string, error)   { return g.out("rev-parse", "--show-cdup") }
func (g workGit) Files(ref string) ([]string, error) {
	s, err := g.out("ls-tree", "-r", "--name-only", ref, "--", ".")
	if err != nil || s == "" {
		return nil, err
	}
	return strings.Split(s, "\n"), nil
}

// runProtoBreaking — buf breaking против базы: целевая ветка PR/MR, локальная ветка или --against.
func runProtoBreaking(ctx context.Context, args []string, env Env) int {
	const cmd = "proto-breaking"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	against := fs.String("against", "", "значение --against buf breaking; перекрывает всё")
	base := fs.String("base", "main", "ветка для сравнения вне CI")
	summary := fs.String("summary", ciout.Dir+"/summary/proto-breaking.md", "куда записать сводку при пропуске")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if err := ciout.Remove(*summary); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	a, skip, err := protobreak.Against(ci, *base, *against, workGit{ctx})
	if err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	if skip != "" {
		fmt.Fprintf(env.Stdout, "%s: %s\n", cmd, skip)
		if l := ci.NoticeLine(cmd, skip); l != "" {
			fmt.Fprintln(env.Stdout, l)
		}
		return writeSummary(env, cmd, *summary, "### proto-breaking: пропущено\n\n"+skip+".\n")
	}
	buf, err := toolCommand(ctx, env, "buf")
	if err != nil {
		fail(env, cmd, "%v", err)
		return toolExitCode(err)
	}
	if _, err := runTool(ctx, nil, env.Stdout, env.Stderr, buf[0], append(buf[1:], "breaking", "--against", a)...); err != nil {
		fail(env, cmd, "buf breaking против %s: %v", a, err)
		return 1
	}
	return 0
}
