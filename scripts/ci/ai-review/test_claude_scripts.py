"""Test jalur provider claude: guard token GitHub di run.sh dan validasi pin di install-claude.sh (tanpa jaringan)."""
import os
import subprocess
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


if __name__ == "__main__":
    unittest.main()
