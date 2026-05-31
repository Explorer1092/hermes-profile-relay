"""Thin CLI wrapper for the hermes-profile-relay Go binary."""

from __future__ import annotations

import os
import shutil
import subprocess
import sys
import argparse
from pathlib import Path


BINARY_NAME = "hermes-profile-relay"
ENV_BINARY = "HERMES_PROFILE_RELAY_BIN"


def _is_executable(path: Path) -> bool:
    return path.is_file() and os.access(path, os.X_OK)


def find_binary() -> str:
    env_path = os.environ.get(ENV_BINARY, "").strip()
    if env_path:
        candidate = Path(env_path).expanduser()
        if _is_executable(candidate):
            return str(candidate)
        raise FileNotFoundError(f"{ENV_BINARY} points to a non-executable file: {candidate}")

    plugin_dir = Path(__file__).resolve().parent
    repo_root = plugin_dir.parents[1] if len(plugin_dir.parents) >= 2 else plugin_dir
    candidates = [
        plugin_dir / "bin" / BINARY_NAME,
        plugin_dir / BINARY_NAME,
        repo_root / "bin" / BINARY_NAME,
    ]
    for candidate in candidates:
        if _is_executable(candidate):
            return str(candidate)

    path_binary = shutil.which(BINARY_NAME)
    if path_binary:
        return path_binary

    raise FileNotFoundError(
        "Could not find hermes-profile-relay. Set HERMES_PROFILE_RELAY_BIN "
        "or put the binary on PATH."
    )


def register_cli(subparser) -> None:
    subparser.add_argument(
        "--config",
        default=None,
        help="Relay config path (default: ~/.hermes/profile-relay.yaml)",
    )
    subparser.add_argument(
        "relay_args",
        nargs=argparse.REMAINDER,
        help="Arguments passed to hermes-profile-relay, such as start/status/stop",
    )


def build_argv(binary: str, args) -> list[str]:
    argv = [binary]
    config = getattr(args, "config", None)
    if config:
        argv.extend(["--config", str(config)])
    relay_args = list(getattr(args, "relay_args", []) or [])
    if relay_args:
        argv.extend(relay_args)
    else:
        argv.append("status")
    return argv


def profile_relay_command(args) -> int:
    try:
        binary = find_binary()
        argv = build_argv(binary, args)
        completed = subprocess.run(argv, check=False)
        return int(completed.returncode)
    except FileNotFoundError as exc:
        print(f"profile-relay: {exc}", file=sys.stderr)
        return 127
    except KeyboardInterrupt:
        return 130


def profile_relay_entrypoint(args) -> None:
    raise SystemExit(profile_relay_command(args))
