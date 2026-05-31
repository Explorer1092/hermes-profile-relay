import argparse
import importlib.util
import os
import stat
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch


PLUGIN_DIR = Path(__file__).resolve().parents[1] / "plugin" / "profile-relay"


class RelayPyTests(unittest.TestCase):
    def _load_relay(self):
        spec = importlib.util.spec_from_file_location("profile_relay_relay", PLUGIN_DIR / "relay.py")
        module = importlib.util.module_from_spec(spec)
        assert spec.loader is not None
        spec.loader.exec_module(module)
        return module

    def _write_executable(self, path: Path) -> Path:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text("#!/bin/sh\n", encoding="utf-8")
        path.chmod(path.stat().st_mode | stat.S_IXUSR)
        return path

    def test_find_binary_prefers_env_override(self):
        relay = self._load_relay()
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "relay-bin"
            binary.write_text("#!/bin/sh\n", encoding="utf-8")
            binary.chmod(0o755)
            with patch.dict(os.environ, {"HERMES_PROFILE_RELAY_BIN": str(binary)}):
                self.assertEqual(relay.find_binary(), str(binary))

    def test_find_binary_uses_plugin_bin_before_repo_bin_and_path(self):
        relay = self._load_relay()
        plugin_binary = PLUGIN_DIR / "bin" / "hermes-profile-relay"
        plugin_local_binary = PLUGIN_DIR / "hermes-profile-relay"
        repo_binary = PLUGIN_DIR.parents[1] / "bin" / "hermes-profile-relay"
        with tempfile.TemporaryDirectory() as tmp:
            path_binary = self._write_executable(Path(tmp) / "hermes-profile-relay")
            with (
                patch.object(relay, "__file__", str(PLUGIN_DIR / "relay.py")),
                patch.dict(os.environ, {"PATH": str(path_binary.parent)}, clear=True),
                patch.object(relay, "_is_executable", side_effect=lambda path: path == plugin_binary),
            ):
                self.assertEqual(relay.find_binary(), str(plugin_binary))

            with (
                patch.object(relay, "__file__", str(PLUGIN_DIR / "relay.py")),
                patch.dict(os.environ, {"PATH": str(path_binary.parent)}, clear=True),
                patch.object(relay, "_is_executable", side_effect=lambda path: path == repo_binary),
            ):
                self.assertEqual(relay.find_binary(), str(repo_binary))

            with (
                patch.object(relay, "__file__", str(PLUGIN_DIR / "relay.py")),
                patch.dict(os.environ, {"PATH": str(path_binary.parent)}, clear=True),
                patch.object(relay, "_is_executable", side_effect=lambda path: path == plugin_local_binary),
            ):
                self.assertEqual(relay.find_binary(), str(plugin_local_binary))

            with (
                patch.object(relay, "__file__", str(PLUGIN_DIR / "relay.py")),
                patch.dict(os.environ, {"PATH": str(path_binary.parent)}, clear=True),
                patch.object(relay, "_is_executable", return_value=False),
            ):
                self.assertEqual(relay.find_binary(), str(path_binary))

    def test_register_cli_parses_config_and_remaining_relay_flags(self):
        relay = self._load_relay()
        parser = argparse.ArgumentParser()
        relay.register_cli(parser)

        args = parser.parse_args(
            ["--config", "/tmp/profile-relay.yaml", "start", "--listen", "127.0.0.1:18080"]
        )

        self.assertEqual(args.config, "/tmp/profile-relay.yaml")
        self.assertEqual(args.relay_args, ["start", "--listen", "127.0.0.1:18080"])

    def test_build_argv_defaults_to_status_when_no_relay_args(self):
        relay = self._load_relay()
        args = argparse.Namespace(relay_args=[], config=None)

        self.assertEqual(
            relay.build_argv("/bin/hermes-profile-relay", args),
            ["/bin/hermes-profile-relay", "status"],
        )

    def test_build_argv_preserves_subcommand_and_config(self):
        relay = self._load_relay()
        args = argparse.Namespace(
            relay_args=["status"],
            config="/tmp/profile-relay.yaml",
        )
        self.assertEqual(
            relay.build_argv("/bin/hermes-profile-relay", args),
            ["/bin/hermes-profile-relay", "--config", "/tmp/profile-relay.yaml", "status"],
        )

    def test_profile_relay_command_runs_binary_and_returns_exit_code(self):
        relay = self._load_relay()
        args = argparse.Namespace(relay_args=["status"], config=None)
        completed = Mock(returncode=42)

        with (
            patch.object(relay, "find_binary", return_value="/bin/hermes-profile-relay"),
            patch.object(relay.subprocess, "run", return_value=completed) as run,
        ):
            exit_code = relay.profile_relay_command(args)

        self.assertEqual(exit_code, 42)
        run.assert_called_once_with(["/bin/hermes-profile-relay", "status"], check=False)

    def test_profile_relay_command_reports_errors_to_stderr_and_returns_127(self):
        relay = self._load_relay()
        args = argparse.Namespace(relay_args=["status"], config=None)

        with (
            patch.object(relay, "find_binary", side_effect=FileNotFoundError("missing relay")),
            patch.object(relay.sys, "stderr") as stderr,
        ):
            exit_code = relay.profile_relay_command(args)

        self.assertEqual(exit_code, 127)
        stderr.write.assert_any_call("profile-relay: missing relay")

    def test_profile_relay_entrypoint_exits_with_command_return_code(self):
        relay = self._load_relay()
        args = argparse.Namespace(relay_args=["status"], config=None)

        with patch.object(relay, "profile_relay_command", return_value=42):
            with self.assertRaises(SystemExit) as caught:
                relay.profile_relay_entrypoint(args)

        self.assertEqual(caught.exception.code, 42)

    def test_register_cli_adds_profile_relay_subcommand(self):
        spec = importlib.util.spec_from_file_location("profile_relay_plugin", PLUGIN_DIR / "__init__.py")
        module = importlib.util.module_from_spec(spec)
        sys.modules[spec.name] = module
        assert spec.loader is not None
        try:
            spec.loader.exec_module(module)
        finally:
            sys.modules.pop(spec.name, None)

        class Context:
            def __init__(self):
                self.calls = []

            def register_cli_command(self, **kwargs):
                self.calls.append(kwargs)

        ctx = Context()
        module.register(ctx)
        self.assertEqual(len(ctx.calls), 1)
        self.assertEqual(ctx.calls[0]["name"], "profile-relay")
        self.assertTrue(callable(ctx.calls[0]["setup_fn"]))
        self.assertTrue(callable(ctx.calls[0]["handler_fn"]))


if __name__ == "__main__":
    unittest.main()
