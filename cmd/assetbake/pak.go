package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/internal/assetcheck"
	"github.com/trogonengine/trogon/simulation/physics"
)

// bakePak bakes a project's asset tree and writes its release pack:
//
//	assetbake pak -root assets -out game.pak [-entry PATH]... [-cache .engine/bake] [-target NAME] [-profile FILE] [-json]
//
// The cache makes a re-bake incremental (only sources whose dependency
// graph changed are baked again); without -cache a fresh temporary cache
// is used. By default, every problem or importer warning fails the
// command, so a pak never ships half-right. The pak is written through a
// temporary file and renamed, then opened and verified.
func bakePak(args []string, out io.Writer) (result error) {
	fs := flag.NewFlagSet("assetbake pak", flag.ContinueOnError)
	root := fs.String("root", "", "asset source directory")
	dst := fs.String("out", "", "pak file to write")
	target := fs.String("target", "", "delivery profile for importers and cache isolation")
	profilePath := fs.String("profile", "", "delivery profile JSON file")
	asJSON := fs.Bool("json", false, "emit a machine-readable delivery report")
	cache := fs.String("cache", "", "bake cache directory (default: a temporary one)")
	var roots []string
	fs.Func("entry", "include this source and its dependencies (root-relative, repeatable)", func(s string) error {
		roots = append(roots, s)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := pakReport{Target: *target, Diagnostics: []bake.Diagnostic{}}
	if *asJSON {
		defer func() { result = report.write(out, result) }()
	}
	policy, err := loadProfile(*profilePath, *target)
	if err != nil {
		return err
	}
	report.Target = policy.Target
	if *root == "" || *dst == "" || fs.NArg() != 0 {
		return errors.New("usage: assetbake pak -root DIR -out FILE [-entry PATH]... [-cache DIR] [-target NAME] [-profile FILE] [-json]")
	}
	// Open may create missing sidecars. Validate before opening the baker,
	// creating a cache or touching the destination.
	types, err := sceneTypes()
	if err != nil {
		return err
	}
	importers := append(bake.DefaultImporters(), bake.Adapt(store.NewSceneImporter(types)))
	selection, problems, err := assetcheck.Plan(*root, importers, roots)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		var msg bytes.Buffer
		for _, p := range problems {
			fmt.Fprintf(&msg, "\n%s: %s", p.Path, p.Msg)
		}
		return fmt.Errorf("asset tree problems:%s", msg.String())
	}
	dir := *cache
	if dir == "" {
		tmp, err := os.MkdirTemp("", "assetbake-pak-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		dir = tmp
	}
	b, err := bake.Open(bake.Config{Root: *root, Importers: importers, CacheDir: dir, Target: policy.Target, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		return err
	}
	defer b.Close()
	if p := b.Problems(); len(p) > 0 {
		return fmt.Errorf("asset tree problems: %v", p)
	}
	report.Sources = selection.Sources
	objects, bakeErr := bakeBundle(context.Background(), b, selection)
	report.Diagnostics = append(report.Diagnostics, b.Diagnostics()...)
	policyErr := policy.evaluate(report.Diagnostics)
	if !*asJSON {
		for _, d := range report.Diagnostics {
			if d.Severity == "warning" {
				if _, err := fmt.Fprintf(out, "%s [%s] %s: %s %s\n", d.Path, d.Code, d.Element, d.Reason, d.Action); err != nil {
					return err
				}
			}
		}
	}
	if bakeErr != nil {
		return bakeErr
	}
	if policyErr != nil {
		return policyErr
	}
	if problems := b.Problems(); len(problems) > 0 {
		return fmt.Errorf("asset output problems: %v", problems)
	}
	tmp, err := os.CreateTemp(filepath.Dir(*dst), "."+filepath.Base(*dst)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	entries := make([]pak.Entry, len(objects))
	for i, o := range objects {
		entries[i] = pak.Entry{GUID: o.GUID, Data: o.Data}
	}
	if err := pak.Write(tmp, entries); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	count, size, err := publishPak(tmp, *dst)
	if err != nil {
		return err
	}
	if !*asJSON {
		fmt.Fprintf(out, "%s: %d entries, %d bytes\n", *dst, count, size)
	}
	return nil
}

// Keep every output of a selected source together, including glTF sub-assets.
// Verify that the chosen target actually produced each referenced GUID.
func bakeBundle(ctx context.Context, b *bake.Baker, selection assetcheck.Selection) ([]bake.Object, error) {
	if len(selection.Sources) == 0 {
		return b.Objects(ctx)
	}
	if err := b.BakePaths(ctx, selection.Sources); err != nil {
		return nil, err
	}
	var objects []bake.Object
	for _, name := range selection.Sources {
		result, err := b.Bake(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if len(result.Outputs) == 0 {
			return nil, fmt.Errorf("%s: selected source produced no assets", name)
		}
		produced := make(map[assets.GUID]bool, len(result.Outputs))
		for _, output := range result.Outputs {
			data, err := b.Open(ctx, output.GUID)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			objects = append(objects, bake.Object{GUID: output.GUID, Data: data})
			produced[output.GUID] = true
		}
		for _, id := range selection.Required[name] {
			if !produced[id] {
				return nil, fmt.Errorf("%s: missing required output %s", name, id)
			}
		}
	}
	return objects, nil
}

// publishPak owns the staged file and closes it before replacing an
// installation, including on systems where open files cannot be renamed.
func publishPak(tmp *os.File, dst string) (int, int64, error) {
	st, err := tmp.Stat()
	if err != nil {
		tmp.Close()
		return 0, 0, err
	}
	r, err := pak.Open(tmp, st.Size(), pak.DefaultLimits())
	if err == nil {
		err = r.Verify()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, 0, fmt.Errorf("written pak does not verify: %w", err)
	}
	if err := replaceFile(tmp.Name(), dst); err != nil {
		return 0, 0, err
	}
	return r.Len(), st.Size(), nil
}

// replaceFile renames the closed temporary file tmp to dst. os.CreateTemp
// makes files that only their owner can read, so the output takes the mode
// of the file it replaces, or 0644 if it is new.
func replaceFile(tmp, dst string) error {
	perm := os.FileMode(0o644)
	info, err := os.Stat(dst)
	switch {
	case err == nil:
		perm = info.Mode().Perm()
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// Match the default engine, scene renderer and physics component schemas.
// The importer hashes the schema set into its cache key. The scene renderer's
// own list would link the GPU backend into this tool; a test compares the two.
func sceneTypes() (*cw.Types, error) {
	types := cw.NewTypes()
	for _, ct := range append(append(cw.EngineTypes(), physics.Components()...),
		cw.Define(gfx.DefaultMeshInstance()), cw.Define(gfx.DefaultSceneLight()),
		cw.Define(gfx.DefaultCamera()), cw.Define(gfx.DefaultSun()),
		cw.Define(gfx.DefaultSceneFog()), cw.Define(gfx.DefaultSceneDecal()),
		cw.Define(gfx.DefaultSceneLens()), cw.Define(gfx.DefaultMorphWeights()),
		cw.Define(gfx.DefaultSceneImpostor()), cw.Define(gfx.DefaultCapsuleShadow()),
		cw.Define(gfx.DefaultSceneClipPlay()), cw.Define(gfx.DefaultSceneCloth()),
		cw.Define(gfx.DefaultSceneClothCollider()), cw.Define(gfx.DefaultSceneTracks()),
		cw.Define(gfx.DefaultSceneTrackSource()), cw.Define(gfx.DefaultSceneGrass()),
		cw.Define(gfx.DefaultSceneGrassPusher()), cw.Define(gfx.DefaultSceneHairVolume()),
		cw.Define(gfx.DefaultScenePortal()), cw.Define(gfx.DefaultSceneScreen()),
		cw.Define(gfx.DefaultSceneVideo()), cw.Define(gfx.DefaultSceneVolume()),
		cw.Define(gfx.DefaultSceneFogVolume()), cw.Define(gfx.DefaultSceneAir()),
		cw.Define(gfx.DefaultSceneAurora()), cw.Define(gfx.DefaultSceneSkyOptics()),
		cw.Define(gfx.DefaultSceneClouds()), cw.Define(gfx.DefaultScenePostVolume()),
		cw.Define(gfx.DefaultSceneHeatHaze()),
	) {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	return types, nil
}
