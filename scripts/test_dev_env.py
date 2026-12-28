#!/usr/bin/env python3
"""Exercise dev env generation and sourcing without Docker or a live database."""

import os
from pathlib import Path
import shutil
import signal
import subprocess
import tempfile
import time
import unittest


ROOT = Path(__file__).resolve().parents[1]
SHELL = shutil.which("dash") or "/bin/sh"

GO = r'''#!/usr/bin/env python3
import os
from pathlib import Path
import sys

args = sys.argv[1:]
if args == ["run", "./cmd/api", "keygen"]:
    print("test-signing-key")
elif args[:1] == ["build"]:
    output = Path(args[args.index("-o") + 1])
    output.parent.mkdir(exist_ok=True)
    output.write_text("""#!/bin/sh
test "$LMS_SIGNING_KEY" = test-signing-key || exit 91
test -n "$LMS_AUDIT_DSN" || exit 92
test -z "${LMS_AUDIT_MIGRATE_DSN+x}" || exit 93
test -z "${LMS_AUDIT_OWNER_PASSWORD+x}" || exit 94
test -z "${LMS_AUDIT_RUNTIME_PASSWORD+x}" || exit 95
touch "$TEST_RUN/api.started"
exec sleep 300
""")
    output.chmod(0o755)
elif args == ["run", "./cmd/crdtool"]:
    assert Path("build").is_dir(), "datamodel must be generated before CRDs"
elif args[:1] == ["run"] and args[1] in ("./cmd/audit-migrate", "./cmd/audit-verify", "./cmd/rbac-migrate", "./cmd/dev-admin-sync"):
    assert os.environ["LMS_SIGNING_KEY"] == "test-signing-key"
    assert os.environ["LMS_AUDIT_MIGRATE_DSN"]
    with open(os.environ["TEST_RUN"] + "/commands", "a") as log:
        log.write(args[1] + "\n")
else:
    raise SystemExit("unexpected go invocation")
'''


class DevEnvTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="lms-dev-env-")
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        for name in ("Makefile", "backend/Makefile", "scripts/dev.sh", "scripts/postgres.sh"):
            target = self.root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / name, target)
        (self.root / "backend/build").mkdir()
        (self.root / "ui/node_modules").mkdir(parents=True)
        self.run_dir = self.root / ".run"
        self.run_dir.mkdir()
        self.bin = self.root / "test-bin"
        self.bin.mkdir()
        self.command("go", GO)
        self.command("docker", '#!/bin/sh\n[ "$1" != inspect ] || echo true\nexit 0\n')
        self.command("kind", '#!/bin/sh\ncase "$*" in "get clusters") echo lms;; *) echo test-kubeconfig;; esac\n')
        self.command("kubectl", '#!/bin/sh\ncase "$*" in *"apply -f -"*) cat >/dev/null;; *) echo https://test-cluster;; esac\n')
        self.command("lsof", "#!/bin/sh\nexit 1\n")
        self.command("node", "#!/bin/sh\nexit 0\n")
        self.command("npm", "#!/bin/sh\nexit 0\n")
        self.command("npx", '#!/bin/sh\ntouch "$TEST_RUN/ui.started"\nexec sleep 300\n')
        self.command("curl", '#!/bin/sh\ncase "$*" in *healthz*) test -f "$TEST_RUN/api.started";; *) test -f "$TEST_RUN/ui.started";; esac\n')
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("LMS_")}
        self.env.update(PATH=str(self.bin) + os.pathsep + os.environ["PATH"], TEST_RUN=str(self.run_dir))

    def command(self, name, text):
        path = self.bin / name
        path.write_text(text)
        path.chmod(0o755)

    def make(self, *args):
        result = subprocess.run(
            ["make", "-s", "-C", "backend", "SHELL=" + SHELL, *args],
            cwd=self.root, env=self.env, capture_output=True, text=True, timeout=15,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def start_dev(self):
        with tempfile.TemporaryFile(mode="w+") as output:
            proc = subprocess.Popen(
                ["make", "-s", "SHELL=" + SHELL, "dev"], cwd=self.root,
                env=self.env, stdout=output, stderr=subprocess.STDOUT, start_new_session=True,
            )
            try:
                deadline = time.monotonic() + 15
                while time.monotonic() < deadline:
                    output.seek(0)
                    text = output.read()
                    if "Carbon LMS is running" in text:
                        return
                    if proc.poll() is not None:
                        self.fail(text)
                    time.sleep(0.05)
                self.fail("dev startup timed out: " + text)
            finally:
                try:
                    os.killpg(proc.pid, signal.SIGTERM)
                except ProcessLookupError:
                    pass
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    os.killpg(proc.pid, signal.SIGKILL)
                    proc.wait(timeout=5)

    def exercise(self, override=None, existing=False):
        if override is not None:
            self.env["LMS_ENV_FILE"] = override
        selected = Path(override or ".env")
        if not selected.is_absolute():
            selected = self.root / "backend" / selected
        original = None
        if existing:
            self.make(".env")
            with selected.open("a") as file:
                file.write("EXISTING_ENV_MARKER=preserve\n")
            original = selected.read_bytes()
        self.start_dev()
        self.assertTrue(selected.exists())
        self.assertEqual(selected.stat().st_mode & 0o777, 0o600)
        self.assertFalse((self.root / ".env").exists())
        if selected.name != ".env":
            self.assertFalse((self.root / "backend/.env").exists())
        if original is not None:
            self.assertEqual(selected.read_bytes(), original)
        self.make("audit-verify")
        self.assertEqual((self.run_dir / "commands").read_text().splitlines(), [
            "./cmd/audit-migrate", "./cmd/rbac-migrate", "./cmd/dev-admin-sync", "./cmd/audit-verify",
        ])

    def test_default_generates_backend_env(self):
        self.exercise()

    def test_fresh_checkout_generates_datamodel_before_crds(self):
        (self.root / "backend/build").rmdir()
        script = self.root / "backend/scripts/build_datamodel.sh"
        script.parent.mkdir()
        script.write_text('#!/bin/sh\nmkdir -p build\ntouch "$TEST_RUN/datamodel.generated"\n')
        script.chmod(0o755)
        self.exercise()
        self.assertTrue((self.run_dir / "datamodel.generated").exists())

    def test_default_preserves_existing_env(self):
        self.exercise(existing=True)

    def test_dot_relative_override(self):
        self.exercise("./.env")

    def test_named_relative_override(self):
        self.exercise("chosen.env", existing=True)

    def test_absolute_override(self):
        self.exercise(str(self.root / "chosen.env"))

    def test_make_command_line_override(self):
        self.make("LMS_ENV_FILE=./.env", ".env", "audit-migrate", "audit-verify")
        self.assertTrue((self.root / "backend/.env").exists())
        self.assertFalse((self.root / ".env").exists())

    def test_postgres_relative_override_from_root(self):
        self.make(".env")
        selected = self.root / "backend/.env"
        original = selected.read_bytes()
        self.env["LMS_ENV_FILE"] = "./.env"
        result = subprocess.run(
            ["bash", "scripts/postgres.sh", "env"], cwd=self.root, env=self.env,
            capture_output=True, text=True, timeout=10,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(selected.read_bytes(), original)

    def test_missing_env_stops_before_migration(self):
        result = subprocess.run(
            ["make", "-s", "-C", "backend", "SHELL=" + SHELL, "audit-migrate"],
            cwd=self.root, env=self.env, capture_output=True, text=True, timeout=10,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.run_dir / "commands").exists())


if __name__ == "__main__":
    unittest.main(verbosity=2)
