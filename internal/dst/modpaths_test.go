package dst

import (
	"os"
	"path/filepath"
	"testing"
)

func writeModinfo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "modinfo.lua"), []byte("name = \"测试 Mod\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestModDirFindsWorkshopContent(t *testing.T) {
	root := t.TempDir()
	// <root>/steamcmd/steamapps/common/DST is the install root; the mod lives in
	// the workshop content folder, not under the game's mods directory.
	install := filepath.Join(root, "steamcmd", "steamapps", "common", "Don't Starve Together")
	if err := os.MkdirAll(filepath.Join(install, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeModinfo(t, filepath.Join(root, "steamcmd", "steamapps", "workshop", "content", workshopApp, "777001"))

	if !ModDownloaded(install, filepath.Join(root, "steamcmd"), "777001") {
		t.Fatal("workshop content mod should count as downloaded")
	}
	if got := ModNameAt(install, filepath.Join(root, "steamcmd"), "777001"); got != "测试 Mod" {
		t.Fatalf("ModNameAt = %q", got)
	}
	if ModDownloaded(install, filepath.Join(root, "steamcmd"), "777999") {
		t.Fatal("missing mod must not report downloaded")
	}
}

func TestModDirIgnoresEmptyFolder(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "mods", "workshop-555")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if ModDownloaded(root, "", "555") {
		t.Fatal("an empty folder is not a usable mod")
	}
}

func TestModDirAcceptsSymlinkedModsFolder(t *testing.T) {
	root := t.TempDir()
	install := filepath.Join(root, "steam", "steamapps", "common", "DST")
	target := filepath.Join(root, "steam", "steamapps", "workshop", "content", workshopApp, "4242")
	writeModinfo(t, target)
	if err := os.MkdirAll(filepath.Join(install, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(install, "mods", "workshop-4242")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	// steamCmdDir deliberately wrong: the install root must be enough.
	if !ModDownloaded(install, filepath.Join(root, "not-steam"), "4242") {
		t.Fatal("symlinked workshop mod should be detected")
	}
}

func TestModCandidatesEmptyID(t *testing.T) {
	if got := ModCandidates("/tmp", "/tmp", ""); got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}

// The reported bug: a mod the server loads fine but the panel calls 未下载,
// because it lives in a second Steam library listed in libraryfolders.vdf
// rather than under the configured steamcmd dir.
func TestModDirFindsSecondSteamLibrary(t *testing.T) {
	base := t.TempDir()
	lib1 := filepath.Join(base, "lib1")
	lib2 := filepath.Join(base, "lib2")
	install := filepath.Join(lib1, "steamapps", "common", "Don't Starve Together")
	writeModinfo(t, filepath.Join(lib2, "steamapps", "workshop", "content", workshopApp, "378160973"))

	vdf := "\"LibraryFolders\"\n{\n\t\"0\"\t\t\"" + filepath.ToSlash(lib1) +
		"\"\n\t\"1\"\t\t\"" + filepath.ToSlash(lib2) + "\"\n}\n"
	if err := os.MkdirAll(filepath.Join(lib1, "steamapps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib1, "steamapps", "libraryfolders.vdf"), []byte(vdf), 0o644); err != nil {
		t.Fatal(err)
	}

	if !ModDownloaded(install, lib1, "378160973") {
		cands := ModCandidates(install, lib1, "378160973")
		t.Fatalf("mod in second library should be found; candidates=%v", cands)
	}
	if got := ModNameAt(install, lib1, "378160973"); got != "测试 Mod" {
		t.Fatalf("name from second library = %q", got)
	}
}

func TestLibraryFoldersBothVDFShapes(t *testing.T) {
	base := t.TempDir()
	steamapps := filepath.Join(base, "steamapps")
	if err := os.MkdirAll(steamapps, 0o755); err != nil {
		t.Fatal(err)
	}
	libA := filepath.Join(base, "A")
	libB := filepath.Join(base, "B")
	for _, d := range []string{libA, libB} {
		if err := os.MkdirAll(filepath.Join(d, "steamapps"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Modern nested shape, plus a non-path value that must be ignored.
	nested := `"libraryfolders"
{
	"0"
	{
		"path"		"` + filepath.ToSlash(libA) + `"
		"label"		""
		"name"		"Deathwing"
	}
}
`
	if err := os.WriteFile(filepath.Join(steamapps, "libraryfolders.vdf"), []byte(nested), 0o644); err != nil {
		t.Fatal(err)
	}
	got := libraryFolders(steamapps)
	if len(got) != 1 || filepath.Clean(got[0]) != filepath.Clean(libA) {
		t.Fatalf("nested vdf = %v, want [%s]", got, libA)
	}

	// Legacy flat shape with a steamapps-suffixed entry.
	flat := `"LibraryFolders"
{
	"0"		"` + filepath.ToSlash(libA) + `"
	"1"		"` + filepath.ToSlash(libB) + `/steamapps"
}
`
	if err := os.WriteFile(filepath.Join(steamapps, "libraryfolders.vdf"), []byte(flat), 0o644); err != nil {
		t.Fatal(err)
	}
	got = libraryFolders(steamapps)
	if len(got) != 2 {
		t.Fatalf("flat vdf = %v, want 2 libs", got)
	}
	for _, p := range got {
		if filepath.Base(p) == "steamapps" {
			t.Fatalf("steamapps suffix not normalized: %v", got)
		}
	}
}
