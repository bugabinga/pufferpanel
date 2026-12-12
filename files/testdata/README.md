# Archive test fixtures

`valid-rar5.rar` is an unmodified copy of `github.com/mholt/archiver/v3` v3.5.1 `testdata/sample.rar`.

Source license: MIT, retained in [`LICENSE-archiver-MIT`](LICENSE-archiver-MIT).

`valid.7z` is an unmodified copy of `github.com/bodgit/sevenzip` v1.6.1 `testdata/t0.7z`.

Source module checksum: `h1:kikg2pUMYC9ljU7W9SaqHXhym5HyKm8/M/jd31fYan4=`.

Source license: BSD-3-Clause, retained in [`LICENSE-sevenzip-BSD`](LICENSE-sevenzip-BSD).

`valid-lzma2.7z` was created for this fork with 7-Zip 23.01 (`7z a -bd -m0=lzma2 -mhc=off`) from plain-text `bar` and `foo` files, both authored for this fixture.
Its single coder is LZMA2 with a one-byte property declaring a 4096-byte dictionary, so the 7z extraction path exercises real LZMA2 decompression; `valid.7z` only stores its entries with the copy codec.

`lzma2-invalid-dict.7z` is derived from the fork-authored `valid-lzma2.7z` source fixture.
Its LZMA2 coder property byte was changed from a 4096-byte dictionary to the out-of-range value 41, and the 7z start-header and next-header CRC32 values were recomputed.
The fixture remains a structurally valid 7z header and must be rejected with a LZMA2 properties error before any dictionary allocation.

`valid-ppmd.7z` was created for this fork with 7-Zip 23.01 (`7z a -bd -m0=PPMd -mhc=off`) from plain-text `bar` and `foo` files, both authored for this fixture.
Its single coder is PPMd with five-byte properties declaring order 6 and 65536 bytes of model memory, so the 7z extraction path exercises the fork's capped PPMd decompressor end to end.

`ppmd-oversized-mem.7z` is derived from the fork-authored `valid-ppmd.7z` source fixture.
Its PPMd coder memory property was changed from 65536 bytes to 1073741824 bytes, and the 7z start-header and next-header CRC32 values were recomputed.
The fixture remains a structurally valid and decodable 7z archive (7-Zip 23.01 tests it as OK) and must be rejected with the archive extraction limit before any PPMd model allocation, which the decoder would otherwise make before reading archive data.

`dictionary-512m.rar` is derived from the licensed `valid-rar5.rar` source fixture.

Its first compressed RAR5 file-header dictionary exponent was changed from 32MiB to 512MiB, its unpacked-size-unknown flag set, and its header CRC32 recomputed according to the RAR5 header format parsed by `github.com/nwaples/rardecode/v2` v2.2.0.

The fixture remains a valid single-volume RAR5 header and must be rejected before packed-data decoding or dictionary allocation.

SHA-256:

- `valid-rar5.rar`: `bcf90e753971b927c753f84706f9d1ba8f69f60d3351ff770fa119ee9914c241`
- `valid.7z`: `8b409e4c0422b8f0d2ecea5096aed768e6975d894943498e0431767ba6caacf0`
- `valid-lzma2.7z`: `d7fca04452852f91fd20a824c21e1ddb66883e3b19e415dd94e5577effca1b78`
- `lzma2-invalid-dict.7z`: `c3927160ef758654ace1774f52d3b826385e4110940ee60abbb848f7a6b64c65`
- `valid-ppmd.7z`: `e996baee7a5491a1f7106cff7e73d8fa206a85b1205c9feb96dee4db55239467`
- `ppmd-oversized-mem.7z`: `de7e18999321dc67a0bd90ae9e1c0b45dcf25010f64a16c65aa8c9801f03cd11`
- `dictionary-512m.rar`: `0080b77bb7d3004582d259e7546f28bbbad9b97e6405f188be2331c202bf02ca`
