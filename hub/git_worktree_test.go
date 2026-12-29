package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type removal struct {
	Removed bool   `json:"removed"`
	Reason  string `json:"reason"`
}

func (h *gitHub) add(params string) (path, branch, oid string) {
	h.t.Helper()
	var out struct{ Path, Branch, Oid string }
	if err := json.Unmarshal(h.must("git.worktree-add", params), &out); err != nil {
		h.t.Fatal(err)
	}
	return out.Path, out.Branch, out.Oid
}

func (h *gitHub) remove(path string) removal {
	h.t.Helper()
	var out removal
	if err := json.Unmarshal(h.must("git.worktree-remove", fmt.Sprintf(`{"path":%q}`, path)), &out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

func tempFolder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestGitWorktreeAddMakesOneAndTouchesNothingElse(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	writeTree(t, repo, map[string]string{".gitignore": "secret/\n.env\nnode_modules/\n"})
	gitRun(t, repo, "commit", "-qam", "ignore")
	writeTree(t, repo, map[string]string{".env": "K=1\n", "node_modules/x/index.js": "x\n", "sub/keep": "k\n"})
	head := gitRun(t, repo, "rev-parse", "HEAD")
	dest := filepath.Join(tempFolder(t), "tree")
	ask := in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest))
	path, branch, oid := h.add(ask)
	if path != dest || branch != "intra/one" || oid != head {
		t.Fatalf("made %s %s %s", path, branch, oid)
	}
	for _, carried := range []string{".env", "node_modules/x/index.js"} {
		if !exists(filepath.Join(dest, carried)) {
			t.Fatalf("%s was not carried over", carried)
		}
	}
	writeTree(t, dest, map[string]string{"mine.txt": "work\n"})
	if again, _, at := h.add(ask); again != dest || at != head || !exists(filepath.Join(dest, "mine.txt")) {
		t.Fatalf("the same request again: %s %s", again, at)
	}

	taken := tempFolder(t)
	writeTree(t, taken, map[string]string{"theirs.txt": "theirs\n"})
	gitRun(t, repo, "branch", "theirs")
	for _, bad := range []string{
		fmt.Sprintf(`"dest":%q,"branch":"intra/two"`, taken),
		fmt.Sprintf(`"dest":%q,"branch":"theirs"`, filepath.Join(taken, "new")),
		fmt.Sprintf(`"dest":%q,"branch":"-d"`, filepath.Join(taken, "new")),
		fmt.Sprintf(`"dest":%q,"branch":"intra/two","base":"--force"`, filepath.Join(taken, "new")),
		fmt.Sprintf(`"dest":%q,"branch":"intra/two","base":"nowhere"`, filepath.Join(taken, "new")),
	} {
		h.mustErr("git.worktree-add", in(bad))
	}
	if exists(filepath.Join(taken, "new")) || !exists(filepath.Join(taken, "theirs.txt")) {
		t.Fatal("a refused request changed a folder")
	}
	if branches := gitRun(t, repo, "branch", "--format=%(refname:short)"); branches != "intra/one\nmain\ntheirs" {
		t.Fatalf("branches: %q", branches)
	}
}

func TestGitWorktreeRemoveKeepsWorkAndOtherPeoplesFolders(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	gitRun(t, repo, "config", "status.showUntrackedFiles", "no")
	dest := filepath.Join(tempFolder(t), "tree")
	h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)))
	writeTree(t, dest, map[string]string{"new.txt": "unsaved\n"})
	if got := h.remove(dest); got.Removed || got.Reason != "dirty" || !exists(filepath.Join(dest, "new.txt")) {
		t.Fatalf("unsaved work: %+v", got)
	}
	gitRun(t, dest, "add", "new.txt")
	gitRun(t, dest, "commit", "-qm", "work")
	if got := h.remove(dest); got.Removed || got.Reason != "unmerged" || !exists(dest) {
		t.Fatalf("unmerged work: %+v", got)
	}
	gitRun(t, repo, "merge", "-q", "--ff-only", "intra/one")
	if got := h.remove(dest); !got.Removed || exists(dest) {
		t.Fatalf("merged work: %+v", got)
	}

	foreign := filepath.Join(tempFolder(t), "foreign")
	gitRun(t, repo, "worktree", "add", "-q", foreign, "-b", "foreign")
	for _, theirs := range []string{foreign, repo} {
		if got := h.remove(theirs); got.Removed || got.Reason != "not-ours" || !exists(filepath.Join(theirs, "a.txt")) {
			t.Fatalf("%s: %+v", theirs, got)
		}
	}

	// Ours once, replaced by the person since.
	h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/two"`, dest)))
	gitRun(t, repo, "worktree", "remove", dest)
	writeTree(t, dest, map[string]string{"theirs.txt": "theirs\n"})
	if got := h.remove(dest); got.Removed || !exists(filepath.Join(dest, "theirs.txt")) {
		t.Fatalf("a folder that took the old one's place: %+v", got)
	}
}

// Git itself removes a worktree with every file it ignores in it, and says nothing.
func TestGitWorktreeRemoveKeepsAPersonsIgnoredFiles(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	writeTree(t, repo, map[string]string{".gitignore": ".env\n*.key\nnode_modules/\ndist/\nbuild/\nvenv/\ndata/\ncompiled/\n", "lib/package.json": "{}\n"})
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-qm", "ignore")
	writeTree(t, repo, map[string]string{".env": "K=1\n"})
	dest := filepath.Join(tempFolder(t), "tree")
	h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)))
	if !exists(filepath.Join(dest, ".env")) {
		t.Fatal("the project's .env was not carried over")
	}
	// Made again by a tool: known by a name only tools use, by its tag, or by what makes it standing beside it.
	writeTree(t, dest, map[string]string{"node_modules/x/index.js": "x\n", "lib/dist/out.js": "o\n", "compiled/CACHEDIR.TAG": "Signature: 8a477f597d28d172789f06886806bc55\n", "tool/.gitignore": "*\n", "tool/pyvenv.cfg": "v\n", "venv/pyvenv.cfg": "v\n"})
	// `build` and `dist` are ordinary words, and so is `venv`. A `.gitignore` of `*` is how a person hides a folder too.
	for _, own := range []string{"other.key", "a folder/é.key", "data/app.db", "build/notes.txt", "docs/dist/list.txt", "docs/venv/notes.txt", "private/.gitignore"} {
		writeTree(t, dest, map[string]string{own: "*\n"})
		if got := h.remove(dest); got.Removed || got.Reason != "ignored" || !exists(filepath.Join(dest, own)) {
			t.Fatalf("%s: %+v", own, got)
		}
		if err := os.Remove(filepath.Join(dest, own)); err != nil {
			t.Fatal(err)
		}
	}
	// Git was told not to look at a file's changes, so it calls the worktree clean.
	was := gitRun(t, dest, "show", "HEAD:.gitignore") + "\n"
	for _, flag := range []string{"skip-worktree", "assume-unchanged"} {
		gitRun(t, dest, "update-index", "--"+flag, ".gitignore")
		writeTree(t, dest, map[string]string{".gitignore": was + "mine\n"})
		if got := h.remove(dest); got.Removed || got.Reason != "ignored" || !exists(dest) {
			t.Fatalf("a file marked %s: %+v", flag, got)
		}
		writeTree(t, dest, map[string]string{".gitignore": was})
		gitRun(t, dest, "update-index", "--no-"+flag, ".gitignore")
	}
	writeTree(t, dest, map[string]string{".env": "K=2\n"})
	if got := h.remove(dest); got.Removed || got.Reason != "ignored" || !exists(filepath.Join(dest, ".env")) {
		t.Fatalf("a .env that is no longer the project's: %+v", got)
	}
	writeTree(t, dest, map[string]string{".env": "K=1\n"})
	if got := h.remove(dest); !got.Removed || exists(dest) {
		t.Fatalf("only what a tool makes again, and the project's own .env: %+v", got)
	}
}

func TestGitWorktreeAddAgainMakesARemovedOneOnItsBranch(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	dest := filepath.Join(tempFolder(t), "tree")
	h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)))
	gitRun(t, dest, "switch", "-qc", "renamed")
	writeTree(t, dest, map[string]string{"new.txt": "work\n"})
	gitRun(t, dest, "add", "new.txt")
	gitRun(t, dest, "commit", "-qm", "work")
	head := gitRun(t, dest, "rev-parse", "HEAD")
	gitRun(t, repo, "merge", "-q", "--ff-only", "renamed")
	// The caller knows only the branch it was made with.
	again := func(when string) {
		t.Helper()
		if path, branch, oid := h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one","again":true`, dest))); path != dest || branch != "renamed" || oid != head {
			t.Fatalf("%s: %s %s %s", when, path, branch, oid)
		}
		if on := gitRun(t, dest, "branch", "--show-current"); on != "renamed" || !exists(filepath.Join(dest, "new.txt")) {
			t.Fatalf("%s: on %q", when, on)
		}
	}
	gone := func() {
		t.Helper()
		if got := h.remove(dest); !got.Removed || exists(dest) {
			t.Fatalf("not removed: %+v", got)
		}
	}
	gone()
	again("removed")
	writeTree(t, dest, map[string]string{"loose.txt": "l\n"})
	again("standing")
	if !exists(filepath.Join(dest, "loose.txt")) {
		t.Fatal("one that stands was made anew")
	}
	if err := os.RemoveAll(dest); err != nil {
		t.Fatal(err)
	}
	again("deleted by hand")
	gone()
	gitRun(t, repo, "branch", "-D", "renamed")
	again("its branch deleted since")

	gone()
	writeTree(t, dest, map[string]string{"theirs.txt": "theirs\n"})
	h.mustErr("git.worktree-add", in(fmt.Sprintf(`"dest":%q,"branch":"intra/one","again":true`, dest)))
	if !exists(filepath.Join(dest, "theirs.txt")) {
		t.Fatal("a folder that took its place was cleared")
	}
	if err := os.RemoveAll(dest); err != nil {
		t.Fatal(err)
	}
	hook(t, repo, "post-checkout", "exit 1")
	h.mustErr("git.worktree-add", in(fmt.Sprintf(`"dest":%q,"branch":"intra/one","again":true`, dest)))
	if exists(dest) || gitRun(t, repo, "rev-parse", "renamed") != head {
		t.Fatal("one cut short left its folder, or took the branch with it")
	}
	if err := os.Remove(filepath.Join(repo, ".git/hooks/post-checkout")); err != nil {
		t.Fatal(err)
	}
	again("cut short before")

	// Nothing says any more what stood in it: other code in its place would pass for the chat's own.
	unknown := filepath.Join(tempFolder(t), "tree")
	if _, msg := h.mustErr("git.worktree-add", in(fmt.Sprintf(`"dest":%q,"branch":"intra/gone","again":true`, unknown))); !strings.Contains(msg, "intra/gone") {
		t.Fatalf("a branch that is gone: %q", msg)
	}
	if exists(unknown) || gitRun(t, repo, "branch", "--list", "intra/gone") != "" {
		t.Fatal("one that can't be brought back left a folder or a branch")
	}
}

// record is what the program keeps of a worktree, where a removal or a making that was cut short is written down.
func (h *gitHub) record(dest string) string {
	h.t.Helper()
	found := ""
	_ = filepath.WalkDir(h.run.root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(filepath.Dir(path), "/worktrees") && strings.HasSuffix(path, ".json") {
			if text, err := os.ReadFile(path); err == nil && strings.Contains(string(text), fmt.Sprintf(`"dest":%q`, dest)) {
				found = path
			}
		}
		return nil
	})
	if found == "" {
		h.t.Fatalf("no record of %s", dest)
	}
	return found
}

// cutShort leaves the record as a program that died left it, just before git was to take the first file.
func (h *gitHub) cutShort(dest string) {
	h.t.Helper()
	path := h.record(dest)
	text, err := os.ReadFile(path)
	if err != nil {
		h.t.Fatal(err)
	}
	var made map[string]any
	if err := json.Unmarshal(text, &made); err != nil {
		h.t.Fatal(err)
	}
	made["pending"], made["again"], made["git"] = true, true, gitRun(h.t, dest, "rev-parse", "--absolute-git-dir")
	text, _ = json.Marshal(made)
	if err := os.WriteFile(path, text, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// A removal that was cut short is no leave to delete: what a person put in the folder since stays, and what git had
// taken comes back.
func TestGitWorktreeRemovalCutShortLosesNothing(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	writeTree(t, repo, map[string]string{".gitignore": "*.key\n", "sub/b.txt": "two\n"})
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-qm", "more")
	dest := filepath.Join(tempFolder(t), "tree")
	h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)))
	git := gitRun(t, dest, "rev-parse", "--absolute-git-dir")
	take := func(names ...string) {
		t.Helper()
		for _, name := range names {
			if err := os.RemoveAll(filepath.Join(dest, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	again := func(when string) {
		t.Helper()
		h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one","again":true`, dest)))
		if on := gitRun(t, dest, "branch", "--show-current"); on != "intra/one" || !exists(filepath.Join(dest, "a.txt")) || !exists(filepath.Join(dest, "sub/b.txt")) {
			t.Fatalf("%s: on %q, not whole", when, on)
		}
	}
	stays := func(name, why string) {
		t.Helper()
		if got := h.remove(dest); got.Removed || got.Reason != why || !exists(filepath.Join(dest, name)) {
			t.Fatalf("%s: %+v", name, got)
		}
	}

	for name, why := range map[string]string{"new.txt": "dirty", "own.key": "ignored"} {
		h.cutShort(dest)
		writeTree(t, dest, map[string]string{name: "mine\n"})
		stays(name, why)
		h.cutShort(dest)
		again("nothing was taken yet, " + name)
		stays(name, why)
		// Git had begun, and had taken what makes the folder a worktree first.
		h.cutShort(dest)
		take(".git", "sub")
		stays(name, why)
		h.cutShort(dest)
		take(".git", "a.txt")
		again("half taken, " + name)
		stays(name, why)
		take(name)
	}
	h.cutShort(dest)
	writeTree(t, dest, map[string]string{"a.txt": "changed\n"})
	take("sub")
	stays("a.txt", "dirty")
	if text, _ := os.ReadFile(filepath.Join(dest, "a.txt")); string(text) != "changed\n" {
		t.Fatalf("a changed file was put back over: %s", text)
	}
	gitRun(t, dest, "checkout", "-q", "--", ".")

	// Being made again when it was cut short: git had not written down yet what is in it.
	h.cutShort(dest)
	take("sub")
	if err := os.Rename(filepath.Join(git, "index"), filepath.Join(git, "index.lock")); err != nil {
		t.Fatal(err)
	}
	writeTree(t, git, map[string]string{"locked": "initializing"})
	again("half made")
	if left := gitRun(t, dest, "status", "--porcelain"); left != "" {
		t.Fatalf("half made, then: %s", left)
	}

	h.cutShort(dest)
	take(".git", "a.txt")
	if got := h.remove(dest); !got.Removed || exists(dest) || strings.Contains(gitRun(t, repo, "worktree", "list"), dest) {
		t.Fatalf("with nothing of anybody's in it: %+v", got)
	}
	again("removed at last")

	// A folder of somebody else's took its place.
	h.cutShort(dest)
	take("")
	gitRun(t, filepath.Dir(dest), "init", "-q", dest)
	writeTree(t, dest, map[string]string{"theirs.txt": "theirs\n"})
	stays("theirs.txt", "not-ours")
}

// The person's own worktrees are theirs, also while git can't see one, as on a disk that is not plugged in: archiving
// and coming back never make git forget it, with what was staged there.
func TestGitWorktreeForgetsNoneOfThePersons(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	own, away := filepath.Join(tempFolder(t), "own"), filepath.Join(tempFolder(t), "away")
	gitRun(t, repo, "worktree", "add", "-q", "--detach", own)
	writeTree(t, own, map[string]string{"staged.txt": "s\n"})
	gitRun(t, own, "add", "staged.txt")
	if err := os.Rename(own, away); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(tempFolder(t), "tree")
	ask := fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)
	knows := func(when string) {
		t.Helper()
		if !strings.Contains(gitRun(t, repo, "worktree", "list"), own) {
			t.Fatalf("%s: git forgot the person's own worktree", when)
		}
	}
	h.add(in(ask))
	h.remove(dest)
	knows("archived")
	h.add(in(ask + `,"again":true`))
	knows("brought back")
	if err := os.RemoveAll(dest); err != nil {
		t.Fatal(err)
	}
	h.add(in(ask + `,"again":true`))
	knows("brought back after it was deleted by hand")
	if err := os.RemoveAll(dest); err != nil {
		t.Fatal(err)
	}
	h.must("git.worktree-remove", fmt.Sprintf(`{"path":%q,"discard":true}`, dest))
	knows("thrown away")
	if listed := gitRun(t, repo, "worktree", "list"); strings.Contains(listed, dest) || gitRun(t, repo, "branch", "--list", "intra/one") != "" {
		t.Fatalf("thrown away, and still there: %s", listed)
	}
	if err := os.Rename(away, own); err != nil {
		t.Fatal(err)
	}
	if staged := gitRun(t, own, "diff", "--cached", "--name-only"); staged != "staged.txt" {
		t.Fatalf("what was staged there: %q", staged)
	}
}

func TestGitWorktreeAddCutShortLeavesNothing(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	hook(t, repo, "post-checkout", "exit 1")
	dest := filepath.Join(tempFolder(t), "tree")
	h.mustErr("git.worktree-add", in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)))
	if exists(dest) || gitRun(t, repo, "branch", "--list", "intra/one") != "" {
		t.Fatal("a failed checkout left its folder or branch")
	}
	if listed := gitRun(t, repo, "worktree", "list"); strings.Contains(listed, "\n") {
		t.Fatalf("still listed: %s", listed)
	}
}

func TestGitTaskFolder(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	project := tempFolder(t)
	for _, name := range []string{"api", "web", "libs/core"} {
		dir := filepath.Join(project, name)
		writeTree(t, dir, map[string]string{"a.txt": name + "\n"})
		gitRun(t, dir, "init", "-q", "-b", "main")
		gitRun(t, dir, "config", "user.name", "Git Test")
		gitRun(t, dir, "config", "user.email", "git@test.local")
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-qm", "first")
	}
	writeTree(t, project, map[string]string{"NOTES.md": "n\n", "libs/readme": "r\n"})
	outside, _ := gitProject(t)
	if err := os.Symlink(outside, filepath.Join(project, "linked")); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tempFolder(t), "task")
	ask := func(repositories string) string {
		return fmt.Sprintf(`{"cwd":%q,"dest":%q,"branch":"intra/task","repositories":[%s]}`, project, root, repositories)
	}
	for _, bad := range []string{`"missing"`, `"../api"`, `"NOTES.md"`, `"linked"`, `"libs"`, `"api","api/x"`} {
		h.mustErr("git.worktree-add", ask(bad))
		if exists(root) {
			t.Fatalf("%s left a folder behind", bad)
		}
	}

	h.add(ask(`"api"`))
	linked := func(name string) bool {
		info, err := os.Lstat(filepath.Join(root, name))
		return err == nil && info.Mode()&os.ModeSymlink != 0
	}
	if linked("api") || !linked("web") || !linked("NOTES.md") || !linked("libs") {
		t.Fatal("not laid out as the project")
	}
	h.add(ask(`"api","libs/core"`))
	if linked("libs") || !linked("libs/readme") || gitRun(t, filepath.Join(root, "libs/core"), "branch", "--show-current") != "intra/task" {
		t.Fatal("adding a repository later")
	}
	var head struct{ ProjectRoot string }
	if err := json.Unmarshal(h.must("git.head", fmt.Sprintf(`{"cwd":%q}`, root)), &head); err != nil || head.ProjectRoot != project {
		t.Fatalf("a task folder's project: %+v %v", head, err)
	}

	writeTree(t, root, map[string]string{"libs/core/new.txt": "unsaved\n"})
	if got := h.remove(root); got.Removed || got.Reason != "dirty" || !exists(filepath.Join(root, "libs/core/new.txt")) {
		t.Fatalf("unsaved work in a task folder: %+v", got)
	}
	if !exists(filepath.Join(root, "api/a.txt")) {
		t.Fatal("one repository went while another had to stay")
	}
	if err := os.Remove(filepath.Join(root, "libs/core/new.txt")); err != nil {
		t.Fatal(err)
	}
	if got := h.remove(root); !got.Removed || exists(root) {
		t.Fatalf("a clean task folder: %+v", got)
	}
	h.add(fmt.Sprintf(`{"cwd":%q,"dest":%q,"branch":"intra/task","again":true}`, project, root))
	for _, one := range []string{"api", "libs/core"} {
		if linked(one) || gitRun(t, filepath.Join(root, one), "branch", "--show-current") != "intra/task" {
			t.Fatalf("%s was not made again", one)
		}
	}
	if !linked("web") || !linked("NOTES.md") || !linked("libs/readme") {
		t.Fatal("not laid out again as the project")
	}
	if got := h.remove(root); !got.Removed || exists(root) {
		t.Fatalf("removed once more: %+v", got)
	}
	for _, kept := range []string{"NOTES.md", "web/a.txt", "libs/readme", "api/a.txt"} {
		if !exists(filepath.Join(project, kept)) {
			t.Fatalf("removal reached the project: %s", kept)
		}
	}
}

func TestGitHead(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	head := func(params string) string { return string(h.must("git.head", params)) }
	if got := head(in("")); got != `{"branch":"main","worktree":false,"projectRoot":null}` {
		t.Fatal(got)
	}
	writeTree(t, repo, map[string]string{"a.txt": "two\n"})
	if got := head(in(`"dirty":true`)); !strings.Contains(got, `"dirty":true`) {
		t.Fatal(got)
	}
	dest := filepath.Join(tempFolder(t), "tree")
	h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)))
	want := fmt.Sprintf(`{"branch":"intra/one","worktree":true,"projectRoot":%q}`, repo)
	if got := head(fmt.Sprintf(`{"cwd":%q}`, dest)); got != want {
		t.Fatal(got)
	}
	gitRun(t, dest, "checkout", "-q", "--detach")
	if got := head(fmt.Sprintf(`{"cwd":%q}`, dest)); !strings.HasPrefix(got, `{"branch":null,"worktree":true`) {
		t.Fatal(got)
	}
	// The project's own folder on no branch is still a repository, clean or not.
	gitRun(t, repo, "checkout", "-q", "--detach")
	if got := head(in("")); got != `{"branch":null,"worktree":false,"projectRoot":null,"detached":true}` {
		t.Fatal(got)
	}
	// Before the first commit it has a branch, and nothing a worktree could start from.
	unborn := tempFolder(t)
	gitRun(t, unborn, "init", "-q", "-b", "trunk")
	if got := head(fmt.Sprintf(`{"cwd":%q}`, unborn)); got != `{"branch":"trunk","worktree":false,"projectRoot":null,"unborn":true}` {
		t.Fatal(got)
	}
	for _, none := range []string{tempFolder(t), filepath.Join(dest, "gone")} {
		if got := head(fmt.Sprintf(`{"cwd":%q}`, none)); got != `{"branch":null,"worktree":false,"projectRoot":null}` {
			t.Fatal(got)
		}
	}
}

// The folder's parents need not exist yet, and may be reached through a link: what was made is
// still known as ours afterwards.
func TestGitWorktreeThroughALinkIsStillOurs(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	_, in := gitProject(t)
	link := filepath.Join(tempFolder(t), "link")
	if err := os.Symlink(tempFolder(t), link); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(link, "not", "yet", "tree")
	h.add(in(fmt.Sprintf(`"dest":%q,"branch":"intra/one"`, dest)))
	if got := h.remove(dest); !got.Removed || exists(dest) {
		t.Fatalf("its own worktree: %+v", got)
	}
}

// One an agent made in its shell goes under the same checks, only when it is asked for as such, and comes back.
func TestGitWorktreeRemoveTakesOneMadeElsewhere(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, _ := gitProject(t)
	path := filepath.Join(tempFolder(t), "tree")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "elsewhere", path)
	linked := func(at string) (out removal) {
		t.Helper()
		if err := json.Unmarshal(h.must("git.worktree-remove", fmt.Sprintf(`{"path":%q,"linked":true}`, at)), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	stays := func(why string, got removal) {
		t.Helper()
		if got.Removed || got.Reason != why || !exists(filepath.Join(path, ".git")) {
			t.Fatalf("want it kept as %s, got %+v", why, got)
		}
	}
	stays("not-ours", h.remove(path))
	stays("not-ours", linked(repo))
	gitRun(t, repo, "worktree", "lock", path)
	stays("not-ours", linked(path))
	gitRun(t, repo, "worktree", "unlock", path)
	writeTree(t, path, map[string]string{"mine.txt": "m\n"})
	stays("dirty", linked(path))
	gitRun(t, path, "add", "-A")
	gitRun(t, path, "commit", "-qm", "mine")
	stays("unmerged", linked(path))
	stays("not-ours", h.remove(path))
	gitRun(t, repo, "update-ref", "refs/remotes/origin/elsewhere", "elsewhere")
	if got := linked(path); !got.Removed || exists(path) {
		t.Fatalf("saved, it stayed: %+v", got)
	}
	h.must("git.worktree-add", fmt.Sprintf(`{"cwd":%q,"dest":%q,"branch":"elsewhere","again":true}`, repo, path))
	if on := gitRun(t, path, "symbolic-ref", "--short", "HEAD"); on != "elsewhere" || !exists(filepath.Join(path, "mine.txt")) {
		t.Fatalf("made again on %s", on)
	}
}
