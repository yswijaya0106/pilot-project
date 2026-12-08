"""Test jalur provider claude: guard token GitHub di run.sh dan validasi pin di install-claude.sh (tanpa jaringan)."""
import os
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


def run(script, env):
    base = {"PATH": os.environ["PATH"], "HOME": os.environ.get("HOME", "/tmp")}
    base.update(env)
    return subprocess.run(["bash", os.path.join(HERE, script)], env=base, capture_output=True, text=True, timeout=30)


class RunShTokenGuard(unittest.TestCase):
    def test_refuses_when_github_token_present(self):
        for var in ("GITHUB_TOKEN", "GH_TOKEN", "ACTIONS_RUNTIME_TOKEN", "ACTIONS_ID_TOKEN_REQUEST_TOKEN"):
            with self.subTest(var=var):
                r = run("run.sh", {"ANTHROPIC_API_KEY": "x" * 20, var: "y" * 20})
                self.assertNotEqual(r.returncode, 0)
                self.assertIn("menolak berjalan: " + var, r.stderr)

    def test_requires_model_key(self):
        r = run("run.sh", {})
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("ANTHROPIC_API_KEY", r.stderr)


class InstallPinValidation(unittest.TestCase):
    def test_requires_pin(self):
        r = run("install-claude.sh", {})
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("CLAUDE_CODE_VERSION", r.stderr)

    def test_rejects_non_version_pin(self):
        for pin in ("latest", "2.1.337; echo injected", "stable", "1", ".", "2.1", "2.1.337.1"):
            with self.subTest(pin=pin):
                r = run("install-claude.sh", {"CLAUDE_CODE_VERSION": pin})
                self.assertNotEqual(r.returncode, 0)
                self.assertIn("harus berupa versi X.Y.Z", r.stderr)


class InstallVersionCheck(unittest.TestCase):
    """Installer palsu lewat stub curl (tanpa jaringan): versi terpasang harus sama persis dengan pin."""

    def install_with(self, installed_version_output, pin="2.1.337"):
        with tempfile.TemporaryDirectory() as home:
            stubs = os.path.join(home, "stubs")
            os.makedirs(stubs)
            fake_installer = (
                'mkdir -p "$HOME/.local/bin"\n'
                "printf '#!/bin/sh\\necho \"%s\"\\n' > \"$HOME/.local/bin/claude\"\n"
                'chmod +x "$HOME/.local/bin/claude"\n'
            ) % installed_version_output
            curl = os.path.join(stubs, "curl")
            with open(curl, "w") as f:
                f.write("#!/bin/sh\ncat <<'EOS'\n" + fake_installer + "EOS\n")
            os.chmod(curl, 0o755)
            gh_path = os.path.join(home, "github_path")
            r = subprocess.run(
                ["bash", os.path.join(HERE, "install-claude.sh")],
                env={"PATH": stubs + ":" + os.environ["PATH"], "HOME": home,
                     "CLAUDE_CODE_VERSION": pin, "GITHUB_PATH": gh_path},
                capture_output=True, text=True, timeout=30)
            written = ""
            if os.path.exists(gh_path):
                with open(gh_path) as f:
                    written = f.read()
            return r, written

    def test_exact_version_accepted(self):
        r, written = self.install_with("2.1.337 (Claude Code)")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn(".local/bin", written)

    def test_mismatch_rejected(self):
        for out in ("2.1.3370 (Claude Code)", "2.1.336 (Claude Code)", "12.1.337 (Claude Code)"):
            with self.subTest(out=out):
                r, written = self.install_with(out)
                self.assertNotEqual(r.returncode, 0)
                self.assertIn("tidak sama dengan pin", r.stderr)
                self.assertEqual(written, "")

    def test_unparseable_version_rejected(self):
        r, written = self.install_with("Claude Code")
        self.assertNotEqual(r.returncode, 0)
        self.assertEqual(written, "")


if __name__ == "__main__":
    unittest.main()
