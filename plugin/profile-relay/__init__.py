"""Hermes plugin entry point for the profile relay CLI."""

from __future__ import annotations

from .relay import profile_relay_entrypoint, register_cli


def register(ctx) -> None:
    ctx.register_cli_command(
        name="profile-relay",
        help="Run and inspect the Hermes profile relay",
        setup_fn=register_cli,
        handler_fn=profile_relay_entrypoint,
        description=(
            "Thin wrapper around the hermes-profile-relay binary. It exposes "
            "one OpenAI-compatible endpoint and routes requests to Hermes "
            "profiles by model name."
        ),
    )
