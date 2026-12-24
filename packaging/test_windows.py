import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import desktop
import windows


class WindowsTests(unittest.TestCase):
    def test_certificate_selection(self):
        with patch("windows.subprocess.run") as run:
            with self.assertRaises(ValueError):
                windows.sign("game.exe", " ")
            run.assert_not_called()
            with patch("windows.os.name", "nt"), patch("windows.shutil.which", return_value="signtool.exe"):
                windows.sign("game.exe", "1" * 40)
                self.assertEqual(run.call_args_list[0].args[0],
                                 ["signtool.exe", "sign", "/sha1", "1" * 40, "/fd", "SHA256", "game.exe"])
                self.assertEqual(run.call_args_list[1].args[0],
                                 ["signtool.exe", "verify", "/pa", "game.exe"])

    def test_invalid_title(self):
        for bad in ["", " ", " Game", "Game ", ".Game", "../Other", "Either/Or", "Name.", "CON", "App: Game",
                    "Who?", "line\nbreak", "x" * 77]:
            with self.subTest(bad=bad), self.assertRaisesRegex(ValueError, "invalid display title"):
                windows.prepare(None, None, bad, None)

    def test_title(self):
        for title in ["Dragon's Den", "Go! Go!", "Salt & Sail", "Now, Voyager", "¡Olé!", "Café #2 (demo)", "x" * 76]:
            with self.subTest(title=title):
                windows.check_title(title)

    @patch.dict(os.environ, GOWORK="off")
    def test_setup(self):
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp)
            (p / "go.mod").write_text("module example.org/demo\n\ngo 1.27.1\n")
            (p / "main.go").write_text("package main\nfunc main() {}\n")
            (p / "data").mkdir()
            (p / "data/level").write_bytes(b"level")
            archive = p / "demo.zip"
            desktop.build(p, archive, "demo", "windows-amd64", "release", assets=p / "data")
            exe = p / "demo-setup.exe"
            icon = windows.ROOT.parent / "docs/brand/trogon.ico"
            windows.build(archive, exe, "Dragon's Den & Co!", icon)
            self.assertTrue(exe.read_bytes().startswith(b"MZ"))
            stage = p / "stage"
            stage.mkdir()
            windows.prepare(archive, stage, "Demo", icon)
            (stage / "install_test.go").write_text(LIFECYCLE)
            subprocess.run(["go", "test", "-count=1", "."], cwd=stage, check=True)


# Run the actual install and remove logic on the build machine. Only
# shortcut creation needs a Windows COM session, so substitute link bytes.
LIFECYCLE = """
package main
import ("os"; "path/filepath"; "testing"; "errors")
func TestLifecycle(t *testing.T) {
    g,err:=readGame()
    if err!=nil || g.Name!="demo"{t.Fatal(err,g)}
    root:=t.TempDir()
    dir:=filepath.Join(root,"demo")
    link:=filepath.Join(root,"demo.lnk")
    makeLink:=func(p string)error{return os.WriteFile(p,[]byte("link"),0600)}
    missing:=func(p string){
        if _,err:=os.Lstat(p);!errors.Is(err,os.ErrNotExist){t.Fatal(p,err)}
    }
    if err:=g.install(dir,link,makeLink);err!=nil{t.Fatal(err)}
    if err:=g.remove(dir,link);err!=nil{t.Fatal(err)}
    missing(dir)
    missing(link)
    if err:=makeLink(link);err!=nil{t.Fatal(err)}
    if err:=g.install(dir,link,makeLink);err==nil{t.Fatal("overwrote shortcut")}
    missing(dir)
    if err:=os.Remove(link);err!=nil{t.Fatal(err)}
    if err:=g.install(dir,link,makeLink);err!=nil{t.Fatal(err)}
    if err:=g.install(dir,link,makeLink);err==nil{t.Fatal("replaced install")}
    files:=[]string{filepath.Join(dir,"assets/level"),filepath.Join(dir,"save"),link}
    for _,f:=range files{
        if err:=os.WriteFile(f,[]byte("user"),0600);err!=nil{t.Fatal(err)}
    }
    if err:=g.remove(dir,link);err!=nil{t.Fatal(err)}
    missing(filepath.Join(dir,"demo.exe"))
    missing(filepath.Join(dir,"game.ico"))
    for _,f:=range files{
        if b,err:=os.ReadFile(f);err!=nil||string(b)!="user"{t.Fatal(f,err)}
    }
    if err:=g.remove(dir,link);err==nil{t.Fatal("uninstalled unowned directory")}
}
"""
