# Security policy

fleetd runs as root on every managed machine, so security reports are handled first.

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private vulnerability reporting
(**Security → Report a vulnerability** on the repository page), or e-mail wy0558@gmail.com.
Include the version, a description, and steps to reproduce. You should get a reply within a week.

## Supported versions

Only the latest release receives fixes.

## Security model in short

- A compromised server cannot run commands: agents only execute commands signed by keys in their own
  `trusted_signers`, and only within the permission level set in their own config.
- A compromised server cannot push agent builds: agents only install releases signed by their `release_key`.
- Agent traffic is end-to-end encrypted and mutually authenticated with Noise, independent of TLS.

Known limitations are listed in [docs/design.md](docs/design.md#known-limitations).

## Hardening checklist

- Serve the admin UI over HTTPS only; keep the server's listen addresses on loopback or a private network.
- Enable two-factor login for every admin: `fleetd-server admin-add -totp <user>`.
- Keep `release.key` offline and backed up; never copy it to the server.
- Give agents the lowest permission that works (`monitor`, then `allowlist`, then `full`).
