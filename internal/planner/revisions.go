package planner

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
	"github.com/keeldock-platform/ci-kit/internal/config"
)

func projectRevisions(ctx context.Context, root string, units []catalog.Unit,
	opts Options) (nxProjection, string) {
	if opts.Base == "" && opts.SHA == "" {
		p, reason := projectWithAudit(ctx, root, units, opts)
		if reason == "" {
			projectChecks(&p, units)
		}
		return p, reason
	}
	combined := nxProjection{}
	for index, revision := range []string{opts.Base, opts.SHA} {
		p, reason := projectRevision(ctx, root, revision, units, opts)
		if reason != "" {
			return combined, reason
		}
		mergeProjection(&combined, p, index)
	}
	return combined, ""
}

func projectRevision(ctx context.Context, root, revision string, current []catalog.Unit,
	opts Options) (nxProjection, string) {
	units := current
	if revision == opts.Base {
		var err error
		units, err = catalog.LoadAtContext(ctx, root, revision, opts.Executables["git"])
		if err != nil {
			return nxProjection{}, "base catalogue unavailable"
		}
	}
	snapshot, cleanup, err := revisionSnapshot(ctx, root, revision)
	if err != nil {
		return nxProjection{}, "revision graph unavailable"
	}
	defer cleanup()
	p, reason := projectWithAudit(ctx, snapshot, units, opts)
	if reason == "" {
		projectChecks(&p, units)
	}
	return p, reason
}

func projectWithAudit(ctx context.Context, root string, units []catalog.Unit,
	opts Options) (nxProjection, string) {
	if opts.Audit == nil {
		return projectMetadata(ctx, root, units)
	}
	a := &graphAudit{root: root, opts: *opts.Audit, planning: true}
	ctx = context.WithValue(ctx, auditKey{}, a)
	p, reason := projectMetadata(ctx, root, units)
	if reason == "" && len(a.unknown) > 0 {
		reason = "unresolved source inputs"
	}
	if reason == "" && len(compareAudit(units, a).Findings) > 0 {
		reason = "source graph audit findings"
	}
	return p, reason
}

func mergeProjection(combined *nxProjection, p nxProjection, index int) {
	for _, c := range p.Checks {
		position := slices.IndexFunc(combined.Checks,
			func(other nxCheck) bool { return other.Name == c.Name })
		if position < 0 {
			combined.Checks = append(combined.Checks, nxCheck{Name: c.Name, Unit: c.Unit,
				Check: c.Check, Groups: map[string][]string{}})
			position = len(combined.Checks) - 1
		}
		for name, patterns := range c.Groups {
			combined.Checks[position].Groups[fmt.Sprintf("r%d_%s", index, name)] = patterns
		}
	}
	combined.Features = append(combined.Features, p.Features...)
	combined.CheckEdges = append(combined.CheckEdges, p.CheckEdges...)
}

func graphContent(name string) bool {
	switch filepath.Ext(name) {
	case ".toml", ".json", ".lock", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".rs":
		return true
	}
	return filepath.Base(name) == "config" || filepath.Base(name) == "rust-toolchain"
}

func revisionAvailability(ctx context.Context, root string, opts Options) string {
	for _, sha := range []string{opts.Base, opts.SHA} {
		if _, err := git(ctx, root, "cat-file", "-e", sha+"^{commit}"); err != nil {
			return "missing revision object"
		}
	}
	if _, err := git(ctx, root, "merge-base", "--is-ancestor", opts.Base, opts.SHA); err != nil {
		return "base is not ancestor"
	}
	shallow, err := git(ctx, root, "rev-parse", "--is-shallow-repository")
	if err != nil || strings.TrimSpace(string(shallow)) != "false" {
		return "incomplete repository"
	}
	return ""
}

func revisionSnapshot(ctx context.Context, root, revision string) (string, func(), error) {
	raw, err := git(ctx, root, "ls-tree", "-r", "-z", revision)
	if err != nil {
		return "", nil, err
	}
	snapshot, cleanup, err := newAnalysisWorkspace()
	if err != nil {
		return "", nil, err
	}
	objects, err := snapshotCensus(snapshot, raw)
	if err == nil {
		err = snapshotContent(ctx, root, revision, snapshot, objects)
	}
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return snapshot, cleanup, nil
}

func snapshotCensus(root string, raw []byte) (map[string]string, error) {
	objects := map[string]string{}
	records := bytes.Split(raw, []byte{0})
	if len(records) > 100001 {
		return nil, ErrInvalid
	}
	for _, record := range records {
		if len(record) == 0 {
			continue
		}
		header, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || !safeTransport(name) {
			return nil, ErrInvalid
		}
		if fields[0] != "100644" && fields[0] != "100755" {
			return nil, ErrInvalid
		}
		path, err := config.SafePath(root, name)
		if err != nil {
			return nil, err
		}
		if os.MkdirAll(filepath.Dir(path), 0700) != nil {
			return nil, ErrInvalid
		}
		if os.WriteFile(path, nil, 0600) != nil {
			return nil, ErrInvalid
		}
		if graphContent(name) {
			objects[name] = fields[2]
		}
	}
	return objects, nil
}

func snapshotContent(ctx context.Context, root, revision, snapshot string,
	objects map[string]string) error {
	if len(objects) == 0 {
		return nil
	}
	names := make([]string, 0, len(objects))
	for name := range objects {
		names = append(names, ":(literal)"+name)
	}
	sort.Strings(names)
	args := append([]string{"archive", "--format=tar", revision, "--"}, names...)
	raw, err := git(ctx, root, args...)
	if err != nil {
		return err
	}
	return unpackSnapshot(snapshot, raw, objects)
}

func unpackSnapshot(root string, raw []byte, objects map[string]string) error {
	reader := tar.NewReader(bytes.NewReader(raw))
	seen := map[string]bool{}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir || header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if header.Typeflag != tar.TypeReg || objects[header.Name] == "" || seen[header.Name] {
			return ErrInvalid
		}
		if header.Size > 1<<20 {
			return ErrInvalid
		}
		data, err := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
		if err != nil || int64(len(data)) != header.Size {
			return ErrInvalid
		}
		// Match Git's object identity so export attributes cannot change graph input.
		digest := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(data))), data...))
		if fmt.Sprintf("%x", digest) != objects[header.Name] {
			return ErrInvalid
		}
		path, err := config.SafePath(root, header.Name)
		if err != nil || os.WriteFile(path, data, 0600) != nil {
			return ErrInvalid
		}
		seen[header.Name] = true
	}
	if len(seen) != len(objects) {
		return ErrInvalid
	}
	return nil
}
