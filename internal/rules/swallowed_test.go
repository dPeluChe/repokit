package rules

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwallowed(t *testing.T) {
	for _, c := range []struct {
		file, text string
		want       bool
	}{
		{"src/a.ts", "try {\n  send()\n} catch (e) {\n}\n", true},
		{"src/a.ts", "try { send() } catch {}\n", true},
		{"src/a.ts", "send().catch(() => {})\n", true},
		{"src/a.ts", "send()\n  .catch((e) => { })\n", true},
		{"src/a.ts", "send().catch(() => null)\n", false},
		{"src/a.ts", "try { send() } catch { /* the next tick retries */ }\n", false},
		{"src/a.ts", "try { send() } catch (e) { report(e) }\n", false},
		{"src/a.ts", "try { localStorage.setItem(k, v) } catch {}\n", false},
		{"src/a.ts", "try { localStorage.setItem(k, entry) } catch {}\n", false},
		{"src/a.ts", "await unlink(tmp).catch(() => {})\n", false},
		{"src/a.ts", "await unlink(tmp)\n  .then(next)\n  .catch(() => {})\n", false},
		{"src/a.ts", "close()\nawait send()\n  .catch(() => {})\n", true},
		{"src/a.test.ts", "try { send() } catch {}\n", false},
		{"public/sdk/a.js", "try { send() } catch {}\n", false},
		{"Sources/A.swift", "do { try send() } catch {}\n", true},
		{"AppTests/A.swift", "do { try send() } catch {}\n", false},
		{"a.py", "try:\n    send()\nexcept Exception:\n    pass\n", true},
		{"a.py", "try:\n    send()\nexcept:\n    pass\n", true},
		{"a.py", "try:\n    os.remove(tmp)\nexcept Exception:\n    pass\n", false},
		{"a.py", "try:\n    shutil.rmtree(tmp)\nexcept Exception:\n    pass\n", false},
		{"a.py", "try:\n    cart.remove(item)\nexcept Exception:\n    pass\n", true},
		{"a.py", "try:\n    send()\nexcept (ValueError, Exception) as e: pass\n", true},
		{"a.py", "try:\n    send()\nexcept FileNotFoundError:\n    pass\n", false},
		{"a.py", "try:\n    send()\nexcept Exception:\n    pass  # the queue sends it again\n", false},
		{"a.rs", "fn a() {\n    let _ = fs::write(p, s);\n}\n", true},
		{"a.rs", "fn a() {\n    save(&state)\n        .await\n        .ok();\n}\n", true},
		{"a.rs", "fn a() {\n    if let Err(_) = save() {}\n}\n", true},
		{"a.rs", "fn a() {\n    conn.run(|r| { r.x; }).ok();\n}\n", true},
		{"a.rs", "fn a() {\n    let n = s\n        .parse()\n        .ok();\n}\n", false},
		{"a.rs", "fn a() {\n    pid = s.parse().ok();\n    self.pid = s.parse().ok();\n    return s.parse().ok();\n}\n", false},
		{"a.rs", "fn a() {\n    let _ = save(); // best effort: the next run writes it\n}\n", false},
		{"a.rs", "fn a() {\n    // the cache can be old\n    save().ok();\n}\n", false},
		{"a.rs", "fn a() {\n    let _ = tx.send(1);\n    let _ = fs::remove_file(tmp);\n    let _ = guard;\n}\n", false},
		{"a.rs", "fn a() {}\n\n#[cfg(test)]\nmod tests {\n    fn b() { let _ = save(); }\n}\n", false},
		{"a.rs", "fn a() {\n    if x == 1 { kill(); }\n    save().ok();\n}\n", true},
		{"a.rs", "fn a() {\n    go(); // about go\n    save().ok();\n}\n", true},
		{"a.rs", "fn a() {\n    unsafe { save() }.ok();\n}\n", true},
		{"a.rs", "fn a() {\n    go();\n    // why\n    // more\n    save().ok();\n}\n", false},
		{"a.rs", "fn a() {\n    client.post(url).send().await.ok();\n}\n", true},
		{"a.rs", "fn a() {\n    tx.send(()).ok();\n    let _ = tx.try_send(x);\n}\n", false},
		{"a.rs", "fn a() {\n    let _ = save()?;\n    let _ = save().await?;\n    let _ = save().unwrap();\n    let _ = save().expect(\"must\");\n}\n", false},
		{"a.rs", "fn a() {\n    let _ = save(load()?);\n}\n", true},
		{"a.rs", "fn a() {\n    if let Err(e) = save() {}\n}\n", true},
		{"a.rs", "fn a() {\n    match save() {\n        Err(_) => {}\n        _ => {}\n    }\n}\n", true},
		{"a.rs", "fn a() {\n    match save() {\n        Ok(_) => {}\n        Err(e) => (),\n    }\n}\n", true},
		{"a.rs", "fn a() {\n    match save() {\n        Err(_) => {} // the next tick saves\n        Err(_) => { /* also fine */ }\n        Err(e) => report(e),\n    }\n}\n", false},
		{"a.rs", "fn a() {\n    client.send(request).ok();\n}\n", true},
		{"a.rs", "fn a() {\n    let _ = self.http_client().send(request);\n}\n", true},
		{"a.rs", "fn a() {\n    let _ = HttpClient::new().send(request);\n}\n", true},
		{"a.rs", "fn a() {\n    let _ = self.started.send(1);\n}\n", false},
		{"a.rs", "fn a() {\n    client_tx.send(1).ok();\n}\n", false},
		{"a.rs", "fn a() {\n    if let Err(ref e) = save() {}\n}\n", true},
		{"a.rs", "fn a() {\n    match save() {\n        Err(ref mut e) => {}\n        _ => {}\n    }\n}\n", true},
		{"a.rs", "fn a() {\n    if let Err(Error::Missing) = save() {}\n}\n", false},
		{"a.rs", "fn a() {\n    let _ = save().unwrap_or_else(|e| panic!(\"{e}\"));\n}\n", false},
		{"a.rs", "fn a() {\n    match tx.send(1) {\n        Err(_) => {}\n        _ => {}\n    }\n}\n", false},
		{"tests/a.rs", "fn a() {\n    let _ = save();\n}\n", false},
	} {
		if got := swallows(c.file) != nil && len(silent(c.file, []byte(c.text))) > 0; got != c.want {
			t.Errorf("%s %q: %v", c.file, c.text, got)
		}
	}
	old := "try { send() } catch {}\n"
	if got := swallowed(t, map[string]string{"a.ts": old}, map[string]string{"a.ts": old + "more()\n"}); len(got) > 0 {
		t.Errorf("one that was there: %v", got)
	}
	if got := swallowed(t, map[string]string{"a.ts": old, "b.ts": "x\n"}, map[string]string{"a.ts": "y\n", "b.ts": old}); len(got) > 0 {
		t.Errorf("one that moved: %v", got)
	}
	got := swallowed(t, map[string]string{"a.ts": old}, map[string]string{"a.ts": old + "x\n" + "try { pay() } catch {\n}\n"})
	if len(got) != 1 || !strings.HasPrefix(got[0], "a.ts:3  catch") {
		t.Errorf("only the new one, with its line: %v", got)
	}
}

func swallowed(t *testing.T, before, after map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return string(out)
	}
	write := func(files map[string]string) (names []string) {
		for f, text := range files {
			names = append(names, f)
			at := filepath.Join(root, f)
			if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return names
	}
	git("init", "-q")
	write(before)
	git("add", ".")
	git("commit", "-q", "-m", "x")
	files := write(after)
	diff, err := BranchDiff(root, "HEAD", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Swallowed(root, "HEAD", diff, files)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestFewerTests(t *testing.T) {
	diff := diffOf("src/a.test.ts", `-it("adds", () => {`, `-  test.each([1])("x", f)`, "-test('b', () => {", `-test.describe("cart", () => {`, `-await test.step("pay", f)`, `+it("adds two", () => {`) +
		diffOf("a_test.go", "-func TestA(t *testing.T) {", "-func testHelper() {", "-func (s *Suite) TestLogin() {") +
		diffOf("ATests.cs", "-    [Fact]", "-    public void Adds() {") +
		diffOf("ATests.java", "-  @ParameterizedTest", "-  void adds() {") +
		diffOf("b_test.go", "+func TestB(t *testing.T) {") +
		diffOf("AppTests/A.swift", "-    func testLogin() {", "-    func testLogin(for user: User) {") +
		diffOf("src/a.ts", `-test("not a test file")`) +
		goneOf("tests/test_c.py", "-def test_c():", "-    pass")
	gone, where := FewerTests(diff)
	want := "ATests.cs  1 fewer, ATests.java  1 fewer, AppTests/A.swift  1 fewer, a_test.go  2 fewer, src/a.test.ts  1 fewer, tests/test_c.py  1 fewer"
	if gone != 6 || strings.Join(where, ", ") != want {
		t.Errorf("%d %v", gone, where)
	}
}
