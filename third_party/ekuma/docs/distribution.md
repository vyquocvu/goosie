# License and distribution notices

Ekuma's code is licensed under [0BSD](../LICENSE). The data tables Ekuma generates
from Unicode, CLDR, and ICU releases are licensed under the [Unicode License v3](../internal/unicode/LICENSE).
The historical [Chinese](../internal/intl/calendar/NOTICE-lunarsolar) and [Korean](../internal/intl/calendar/NOTICE-dotnet) calendar tables are licensed under the MIT License.
The ICU4C word-break dictionaries embedded by `intl` include BSD-3-Clause notices ([Burmese](../internal/unicode/wordbreak/NOTICE-burmese), [Chinese/Japanese](../internal/unicode/wordbreak/NOTICE-cj)) as well as IPADIC and ICOT Free Software terms ([Chinese/Japanese](../internal/unicode/wordbreak/NOTICE-cj)).
The [purego](../internal/intl/locale/NOTICE-purego) dependency used by `intl` on `GOOS=darwin` and on Cgo-enabled `GOOS=ios` and `GOOS=android` builds is licensed under the Apache License 2.0 (with Go-derived headers under a BSD-3-Clause notice).

Every build embeds Unicode character, emoji, and normalization (`internal/unorm`) data under the
Unicode License v3, so all distributions must include the Unicode copyright and permission notice.

- Windows builds must also include the [CLDR time zone mapping notice](../internal/datetime/NOTICE),
  even when built without `intl`.
- Builds that import `github.com/hajimehoshi/ekuma/intl` must also include the following notices.
  - [CLDR locale data](../internal/unicode/cldr/NOTICE)
  - [CLDR collation data](../internal/unicode/collation/NOTICE)
  - [ICU calendar data](../internal/intl/calendar/NOTICE)
  - [Historical Chinese calendar data from Lunar-Solar-Calendar-Converter (MIT)](../internal/intl/calendar/NOTICE-lunarsolar)
  - [Historical Korean calendar data from .NET (MIT)](../internal/intl/calendar/NOTICE-dotnet)
  - [purego](https://github.com/ebitengine/purego) ([Apache License 2.0](../internal/intl/locale/NOTICE-purego); linked on `GOOS=darwin`, and on `GOOS=ios` and `GOOS=android` when Cgo is enabled, for system locale detection)
  - ICU4C word break dictionaries
    - [Thai](../internal/unicode/wordbreak/NOTICE-thai)
    - [Khmer](../internal/unicode/wordbreak/NOTICE-khmer)
    - [Burmese](../internal/unicode/wordbreak/NOTICE-burmese)
    - [Chinese/Japanese](../internal/unicode/wordbreak/NOTICE-cj)
