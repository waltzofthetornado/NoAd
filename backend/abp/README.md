# AdBlock Pro DNS core (abp-dns)

This directory contains the `rules`, `server`, `upstream`, `bootstrap`,
`socketmark` and `tproxy` packages from
[Ccmra404/AdBlock-Pro](https://github.com/Ccmra404/AdBlock-Pro), `core/abp-dns`.
Import paths were changed to the local `noad/abp/...` packages so NoAd can
build the core into its single backend binary.

The upstream core is licensed under **GPL-3.0-only**. See
`../../licenses/LICENSE-AdBlock-Pro.txt` and `../../THIRD_PARTY_NOTICES.md`.
NoAd's DNS filtering uses the core's rule engine, DNS listeners and upstream
client; NoAd's own Hosts builder, subscriptions, firewall and status API remain
in the parent package.
