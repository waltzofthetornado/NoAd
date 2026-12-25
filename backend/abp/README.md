# AdBlock Pro upstream components (abp-dns)

This directory retains the `upstream`, `bootstrap` and `socketmark` packages
from [Ccmra404/AdBlock-Pro](https://github.com/Ccmra404/AdBlock-Pro),
`core/abp-dns`. Import paths were changed to the local `noad/abp/...` packages
so NoAd can build them into its single backend binary.

NoAd's DNS filtering now uses AdGuard `dnsproxy` as the DNS server and AdGuard
`urlfilter` for rule matching. The retained upstream client is still used for
its `SO_MARK` socket control, upstream rotation/caching and transport handling,
because dnsproxy has no equivalent exposed mark hook. The original `rules`,
`server` and `tproxy` packages were removed.

The upstream components are licensed under **GPL-3.0-only**. See
`../../licenses/LICENSE-AdBlock-Pro.txt` and `../../THIRD_PARTY_NOTICES.md`.
