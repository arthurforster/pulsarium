# Origin

The code in this repository is newly written. The knowledge about Xiaomi's
unofficial protocol (login, signature, endpoints, field names, codes of the sleep
stages) and the test vectors of the encryption come from these projects, all under
the MIT License:

- https://github.com/kaarlyz/mi-fitness-mcp, commit `e950e019704deb181d5ac9736e1644a0d3cd81ed`
- https://github.com/kubulashvili/mi-fitness-mcp, commit `07b61900fcd0ae364cb5c668256cf0d0b2884c46`
- https://github.com/MarceloJesse/mi-health-mcp, commit `40d341809383519037c6f6191c8a3e713325e967`
  (idea of the list of allowed hosts)

The format of the uploads follows the documentation and the source
of HC Webhook, https://github.com/mcnaveen/health-connect-webhook, commit `e6631bc`.
No code was taken from it.

The login in the browser follows
https://github.com/PiotrMachowski/Xiaomi-cloud-tokens-extractor, commit `c4db715` (MIT).

The access to scales in Xiaomi Home follows
https://github.com/AlexxIT/SmartScaleConnect, commit `a9e5c04`, and
https://github.com/ALittlePandaMan/mijia-desktop, commit `c59eb74` (both MIT).
The list of devices follows https://github.com/al-one/hass-xiaomi-miot, commit
`aab0a99`. No code was taken from them.

The login at Huawei and the access to its cloud follow
https://github.com/and7ey/huawei_health, commit `8785391`, and its fork
https://github.com/naxan6/huawei_health, commit `3464a90` (both MIT). The fields of its records also follow
https://github.com/alexeykomissarov/huaweihealth-mcp and
https://github.com/Ithrael/huawei-health-cloud-export (both MIT). No code was taken from them.

The app for Android contains libraries of AndroidX and Kotlin (Apache License 2.0).

The web interface contains Svelte (MIT), icons of Lucide (ISC) and of Simple Icons (CC0).
The logos are trademarks of their owners and only name the compatible devices.

Copyright (c) 2026 Aleksej Kubulashvili. The license text is in `LICENSE`.

This project is not affiliated with Xiaomi, Huawei or any other vendor.
