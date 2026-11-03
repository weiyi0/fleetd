---
home: true
title: fleetd
heroImage: /logo.svg
heroText: fleetd
tagline: Monitor and control your servers and routers. Even a compromised server cannot run a single command on them.
actions:
  - text: Get started
    link: /guide/quick-start.html
    type: primary
  - text: How it works
    link: /guide/
    type: secondary
features:
  - title: Commands signed in your browser
    details: Every command and terminal session is signed with a key that never leaves your browser. Agents refuse everything else, so the server is not a single point of failure.
  - title: Agents dial out
    details: Machines need no open ports and work behind NAT. Traffic is end-to-end encrypted with Noise, the same cryptography as WireGuard.
  - title: Servers and routers
    details: One static binary for Ubuntu, Debian, CentOS and other systemd hosts, and for OpenWrt / iStoreOS routers. Installed with one command.
  - title: Monitoring and alerts
    details: CPU, memory, disks, network, systemd units, Docker containers and WireGuard peers, with alerts by e-mail.
  - title: Per-machine permissions
    details: Each agent decides for itself whether it only reports metrics, runs a fixed list of actions, or allows anything.
  - title: Signed agent updates
    details: Roll out new agent versions from the admin page. Agents only install builds signed with your offline release key.
footer: MIT licensed
---

![Machines overview](./screenshots/overview.png)
