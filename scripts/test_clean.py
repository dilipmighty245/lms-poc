#!/usr/bin/env python3
"""Test destructive cleanup against isolated fake Docker/kind resources."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]

DOCKER = r'''#!/usr/bin/env python3
import os
from pathlib import Path
import sys
a = sys.argv[1:]
state = Path(os.environ["TEST_STATE"])
if a == ["info"]:
    raise SystemExit(1 if os.environ.get("TEST_DOCKER_DOWN") else 0)
if a[:2] == ["container", "inspect"]:
    assert a[2] == "lms-postgres"
    raise SystemExit(0 if (state / "container").exists() else 1)
if a[:2] == ["volume", "inspect"]:
    assert a[2] == "lms-postgres-data"
    raise SystemExit(0 if (state / "volume").exists() else 1)
if a == ["rm", "-f", "lms-postgres"]:
    (state / "container").unlink()
elif a == ["volume", "rm", "lms-postgres-data"]:
    (state / "volume").unlink()
else:
    raise SystemExit("unexpected Docker action")
'''


class CleanTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="lms-clean-")
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name).resolve()
        (self.root / "scripts").mkdir()
        (self.root / "backend").mkdir()
        shutil.copy2(ROOT / "scripts/clean.sh", self.root / "scripts/clean.sh")
        self.bin = self.root / "test-bin"
        self.bin.mkdir()
        self.state = self.root / "test-state"
        self.state.mkdir()
        for name in ("container", "volume", "cluster"):
            (self.state / name).touch()
        self.command("docker", DOCKER)
        self.command("kind", '#!/bin/sh\n[ "$*" = "delete cluster --name lms" ] || exit 99\nrm -f "$TEST_STATE/cluster"\n')
        self.command("lsof", '#!/bin/sh\ncase "$*" in *-iTCP*) [ -z "$TEST_LISTENER_PID" ] || echo "$TEST_LISTENER_PID";; *) printf "n%s\\n" "${TEST_PROCESS_CWD:-/outside}";; esac\n')
        self.command("pgrep", "#!/bin/sh\nexit 1\n")
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("LMS_") and k != "KIND_CLUSTER"}
        self.env.update(PATH=str(self.bin) + os.pathsep + os.environ["PATH"], TEST_STATE=str(self.state))
        self.generated = ["backend/.env", "backend/.demo-password", "backend/.kubeconfig", ".run/old.log",
                          "backend/build/generated.go", "backend/bin/api", "backend/.tools/compiler",
                          "ui/node_modules/dependency", "ui/dist/index.html", "ui/package-lock.json"]
        for name in self.generated + [".git/keep", "backend/internal/keep.go", "README.md"]:
            p = self.root / name
            p.parent.mkdir(parents=True, exist_ok=True)
            p.write_text("keep-or-remove")

    def command(self, name, text):
        p = self.bin / name
        p.write_text(text)
        p.chmod(0o755)

    def clean(self):
        return subprocess.run(["bash", "scripts/clean.sh"], cwd=self.root, env=self.env,
                              capture_output=True, text=True, timeout=15)

    def test_removes_only_project_data_and_is_idempotent(self):
        for _ in range(2):
            result = self.clean()
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        for name in self.generated:
            self.assertFalse((self.root / name).exists(), name)
        for name in ("container", "volume", "cluster"):
            self.assertFalse((self.state / name).exists())
        for name in (".git/keep", "backend/internal/keep.go", "README.md"):
            self.assertEqual((self.root / name).read_text(), "keep-or-remove")

    def test_docker_failure_preserves_credentials(self):
        self.env["TEST_DOCKER_DOWN"] = "1"
        result = self.clean()
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue((self.root / "backend/.env").exists())
        self.assertTrue((self.state / "volume").exists())

    def test_rejects_source_directory_as_run_override(self):
        self.env["LMS_RUN_DIR"] = str(self.root / "backend")
        result = self.clean()
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue((self.root / "backend/internal/keep.go").exists())

    def test_stops_own_process_but_skips_stale_pid(self):
        for own in (True, False):
            with self.subTest(own=own):
                # Restore fixture artifacts removed by the preceding invocation.
                (self.root / ".run").mkdir(exist_ok=True)
                proc = subprocess.Popen(["sleep", "300"], cwd=self.root)
                try:
                    (self.root / ".run/api.pid").write_text(str(proc.pid) + "\n")
                    self.env["TEST_PROCESS_CWD"] = str(self.root) if own else "/another-project"
                    result = self.clean()
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    if own:
                        self.assertIsNotNone(proc.poll())
                    else:
                        self.assertIsNone(proc.poll())
                finally:
                    if proc.poll() is None:
                        proc.terminate()
                    proc.wait(timeout=5)

    def test_stops_orphaned_listener_without_pid_file(self):
        proc = subprocess.Popen(["sleep", "300"], cwd=self.root)
        try:
            self.env.update(TEST_LISTENER_PID=str(proc.pid), TEST_PROCESS_CWD=str(self.root))
            result = self.clean()
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIsNotNone(proc.poll())
        finally:
            if proc.poll() is None:
                proc.terminate()
            proc.wait(timeout=5)


if __name__ == "__main__":
    unittest.main(verbosity=2)
