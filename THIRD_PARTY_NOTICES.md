# Third-party notices

CryptCentral is licensed under AGPL-3.0-only (see [LICENSE](LICENSE) and [NOTICE.md](NOTICE.md)). The program file contains the following Go modules of other projects, each under its own license. Their license texts are in the source of each module (the version listed here); the most important part is [rclone](https://github.com/rclone/rclone) (MIT, Copyright (C) 2012 by Nick Craig-Wood), which reads and writes the vaults and talks to the clouds.

The icons are by the author of CryptCentral (from the project vault-player) and are part of this project.

[WinFsp](https://winfsp.dev) (GPL-3.0 with a FLOSS exception, Copyright (C) Bill Zissimopoulos), which shows a vault as a drive on Windows, is not part of the program file: on a click, the program downloads its unchanged installer (version 2.2, checked by its SHA-256) and starts it. On Linux, drives use FUSE of the system (the package fuse3).

[FFmpeg](https://ffmpeg.org) (GPL, Copyright (C) the FFmpeg developers), which turns a film into an MP4, is not part of the program file either: on the first *Convert to MP4*, after asking, the program downloads an unchanged build of version 9.1 (checked by its size and SHA-256), from its own mirror (the release `ffmpeg-9.1` of this repository, whose text links the exact source of every build) or from the original: on Windows the full build of [gyan.dev](https://www.gyan.dev/ffmpeg/builds/), on Linux the static build of [BtbN](https://github.com/BtbN/FFmpeg-Builds). It keeps the license file of the build next to it.

[yt-dlp](https://github.com/yt-dlp/yt-dlp) (Unlicense; its ready-made programs contain parts under other licenses, see its repository), which loads videos of video portals, is not part of the program file either: when the first page of a portal is loaded, the program downloads the unchanged newest release from yt-dlp's own release page, and only if its checksum list is signed by the yt-dlp release key built into the program (`internal/ytdlp/signing-key.asc`). When that page cannot be reached, a spare copy takes its place: the release `yt-dlp` of this repository has the same unchanged files with the same signature, and yt-dlp's source code beside them.

[Deno](https://github.com/denoland/deno) (MIT, Copyright the Deno authors), which runs the JavaScript yt-dlp needs for YouTube, is not part of the program file either: with the first YouTube address the program downloads the unchanged build of version 2.9.10 (checked by its size and SHA-256, `internal/ytdlp/deno.json`), from its own mirror (the release `deno-2.9.10` of this repository) or from Deno's own release page.

The rescue file (`CryptCentral-Rescue.html`, built from `rescue/`) contains [tweetnacl](https://github.com/dchest/tweetnacl-js) 1.0.3 (public domain, Unlicense), [scrypt-js](https://github.com/ricmoo/scrypt-js) 3.0.1 and [aes-js](https://github.com/ricmoo/aes-js) 3.1.2 (both MIT, Copyright (c) Richard Moore), unchanged in `rescue/vendor/`, and the alphabet of [base32768](https://github.com/Max-Sum/base32768) (MIT).

This list is made from the program files for Windows and Linux with `go version -m`; it changes when the dependencies change.

| Module | Version | License |
|---|---|---|
| bazil.org/fuse | v0.0.0-20230120002735-62a210ff1fd5 | BSD-3-Clause |
| cloud.google.com/go/auth | v0.24.1-0.20261001053825-dbc26066f70a | Apache-2.0 |
| cloud.google.com/go/auth/oauth2adapt | v0.3.0 | Apache-2.0 |
| cloud.google.com/go/compute/metadata | v0.10.0 | Apache-2.0 |
| fyne.io/systray | v1.12.2 | Apache-2.0 |
| github.com/Azure/go-ntlmssp | v0.1.1 | MIT |
| github.com/IBM/go-sdk-core/v5 | v5.25.1 | Apache-2.0 |
| github.com/Max-Sum/base32768 | v0.0.0-20230304063302-18e6ce5945fd | MIT |
| github.com/Microsoft/go-winio | v0.6.2 | MIT |
| github.com/aalpar/deheap | v1.1.2 | MIT |
| github.com/adrg/xdg | v0.5.3 | MIT |
| github.com/aws/aws-sdk-go-v2 | v1.47.3 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream | v1.7.22 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/config | v1.33.9 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/credentials | v1.20.9 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/feature/ec2/imds | v1.20.3 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/feature/s3/manager | v1.23.14 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/internal/configsources | v1.5.6 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 | v2.8.6 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/internal/v4a | v1.5.6 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding | v1.13.21 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/checksum | v1.11.7 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/presigned-url | v1.14.6 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/s3shared | v1.20.6 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/s3 | v1.114.3 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/signin | v1.10.4 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/sso | v1.38.4 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/ssooidc | v1.43.4 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/sts | v1.51.4 | Apache-2.0 |
| github.com/aws/smithy-go | v1.28.5 | Apache-2.0 |
| github.com/bahlo/generic-list-go | v0.2.0 | BSD-3-Clause |
| github.com/beorn7/perks | v1.0.1 | MIT |
| github.com/buger/jsonparser | v1.2.0 | MIT |
| github.com/cespare/xxhash/v2 | v2.3.0 | MIT |
| github.com/clipperhouse/uax29/v2 | v2.7.0 | MIT |
| github.com/cloudsoda/go-smb2 | v0.0.0-20260918041005-0c5d69b69701 | BSD-2-Clause |
| github.com/cloudsoda/sddl | v0.0.0-20250224235906-926454e91efc | LGPL-3.0 |
| github.com/coreos/go-semver | v0.3.1 | Apache-2.0 |
| github.com/coreos/go-systemd/v22 | v22.6.0 | Apache-2.0 |
| github.com/dropbox/dropbox-sdk-go-unofficial/v6 | v6.6.2 | MIT |
| github.com/felixge/httpsnoop | v1.1.0 | MIT |
| github.com/gabriel-vasile/mimetype | v1.4.16 | MIT |
| github.com/geoffgarside/ber | v1.2.0 | BSD-3-Clause |
| github.com/go-chi/chi/v5 | v5.5.0 | MIT |
| github.com/go-git/go-billy/v5 | v5.9.2 | Apache-2.0 |
| github.com/go-logr/logr | v1.4.4 | Apache-2.0 |
| github.com/go-logr/stdr | v1.2.2 | Apache-2.0 |
| github.com/go-ole/go-ole | v1.3.0 | MIT |
| github.com/go-openapi/errors | v0.22.9 | Apache-2.0 |
| github.com/go-openapi/strfmt | v0.27.3 | Apache-2.0 |
| github.com/go-playground/locales | v0.14.2 | MIT |
| github.com/go-playground/universal-translator | v0.18.2 | MIT |
| github.com/go-playground/validator/v10 | v10.30.5 | MIT |
| github.com/go-viper/mapstructure/v2 | v2.5.0 | MIT |
| github.com/godbus/dbus/v5 | v5.1.0 | BSD-2-Clause |
| github.com/golang-jwt/jwt/v5 | v5.3.1 | MIT |
| github.com/google/s2a-go | v0.1.11 | Apache-2.0 |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause |
| github.com/googleapis/enterprise-certificate-proxy | v0.3.23 | Apache-2.0 |
| github.com/googleapis/gax-go/v2 | v2.26.2 | BSD-3-Clause |
| github.com/hashicorp/go-cleanhttp | v0.5.2 | MPL-2.0 |
| github.com/hashicorp/go-retryablehttp | v0.7.8 | MPL-2.0 |
| github.com/hashicorp/go-uuid | v1.0.3 | MPL-2.0 |
| github.com/inconshreveable/mousetrap | v1.1.0 | Apache-2.0 |
| github.com/jcmturner/aescts/v2 | v2.0.0 | Apache-2.0 |
| github.com/jcmturner/dnsutils/v2 | v2.0.0 | Apache-2.0 |
| github.com/jcmturner/gofork | v1.7.6 | BSD-3-Clause |
| github.com/jcmturner/goidentity/v6 | v6.0.1 | Apache-2.0 |
| github.com/jcmturner/gokrb5/v8 | v8.4.4 | Apache-2.0 |
| github.com/jcmturner/rpc/v2 | v2.0.3 | Apache-2.0 |
| github.com/jlaffaye/ftp | v0.2.5-0.20261123020948-2ec04ba41be0 | ISC |
| github.com/jzelinskie/whirlpool | v0.0.0-20201016144138-0675e54bb004 | BSD-3-Clause |
| github.com/klauspost/cpuid/v2 | v2.4.0 | MIT |
| github.com/koofr/go-httpclient | v0.0.0-20240520111329-e20f8f203988 | MIT |
| github.com/koofr/go-koofrclient | v0.0.0-20221207135200-cbd7fc9ad6a6 | MIT |
| github.com/kr/fs | v0.1.0 | BSD-3-Clause |
| github.com/lanrat/extsort | v1.5.0 | Apache-2.0 |
| github.com/leodido/go-urn | v1.5.0 | MIT |
| github.com/mailru/easyjson | v0.9.2 | MIT |
| github.com/makiuchi-d/gozxing | v0.1.1 | MIT |
| github.com/mattn/go-colorable | v0.1.16 | MIT |
| github.com/mattn/go-isatty | v0.0.23 | MIT |
| github.com/mattn/go-runewidth | v0.0.31 | MIT |
| github.com/mitchellh/go-homedir | v1.1.0 | MIT |
| github.com/moby/sys/mountinfo | v0.7.2 | Apache-2.0 |
| github.com/munnerz/goautoneg | v0.0.0-20191010083416-a7dc8b61c822 | BSD-3-Clause |
| github.com/ncw/swift/v2 | v2.0.5 | MIT |
| github.com/oklog/ulid/v2 | v2.1.2 | Apache-2.0 |
| github.com/peterh/liner | v1.2.3 | MIT |
| github.com/pkg/sftp | v1.13.13 | BSD-2-Clause |
| github.com/pkg/xattr | v0.4.12 | BSD-2-Clause |
| github.com/prometheus/client_golang | v1.25.0 | Apache-2.0 |
| github.com/prometheus/client_model | v0.6.3 | Apache-2.0 |
| github.com/prometheus/common | v0.72.0 | Apache-2.0 |
| github.com/prometheus/procfs | v0.22.0 | Apache-2.0 |
| github.com/rclone/rclone | v1.76.1 | MIT |
| github.com/rfjakob/eme | v1.2.0 | MIT |
| github.com/shirou/gopsutil/v4 | v4.26.9 | BSD-3-Clause |
| github.com/skratchdot/open-golang | v0.0.0-20200116055534-eef842397966 | MIT |
| github.com/spf13/cobra | v1.10.2 | Apache-2.0 |
| github.com/spf13/pflag | v1.0.10 | BSD-3-Clause |
| github.com/t3rm1n4l/go-mega | v0.0.0-20260717075258-c6acd6a5bd04 | MIT |
| github.com/ulikunitz/xz | v0.5.15 | BSD-3-Clause |
| github.com/unknwon/goconfig | v1.0.0 | Apache-2.0 |
| github.com/winfsp/cgofuse | v1.6.1-0.20260531120352-2fa812d1bdc7 | MIT |
| github.com/wk8/go-ordered-map/v2 | v2.1.8 | Apache-2.0 |
| github.com/xanzy/ssh-agent | v0.3.3 | Apache-2.0 |
| github.com/youmark/pkcs8 | v0.0.0-20240726163527-a2c0da244d78 | MIT |
| github.com/yusufpapurcu/wmi | v1.2.4 | MIT |
| github.com/zeebo/blake3 | v0.2.4 | CC0-1.0 |
| github.com/zeebo/xxh3 | v1.1.0 | BSD-2-Clause |
| go.opentelemetry.io/auto/sdk | v1.2.1 | Apache-2.0 |
| go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp | v0.70.0 | Apache-2.0 |
| go.opentelemetry.io/otel | v1.47.0 | Apache-2.0 |
| go.opentelemetry.io/otel/log | v1.47.0 | Apache-2.0 |
| go.opentelemetry.io/otel/metric | v1.47.0 | Apache-2.0 |
| go.opentelemetry.io/otel/trace | v1.47.0 | Apache-2.0 |
| go.yaml.in/yaml/v2 | v2.4.4 | Apache-2.0 |
| golang.org/x/crypto | v0.60.0 | BSD-3-Clause |
| golang.org/x/image | v0.47.0 | BSD-3-Clause |
| golang.org/x/net | v0.64.0 | BSD-3-Clause |
| golang.org/x/oauth2 | v0.37.0 | BSD-3-Clause |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause |
| golang.org/x/sys | v0.50.0 | BSD-3-Clause |
| golang.org/x/term | v0.48.0 | BSD-3-Clause |
| golang.org/x/text | v0.44.0 | BSD-3-Clause |
| golang.org/x/time | v0.16.0 | BSD-3-Clause |
| golang.org/x/xerrors | v0.0.0-20200804184101-5ec99f83aff1 | BSD-3-Clause |
| google.golang.org/api | v0.304.0 | BSD-3-Clause |
| google.golang.org/genproto/googleapis/rpc | v0.0.0-20261005182115-fad411399dd8 | Apache-2.0 |
| google.golang.org/grpc | v1.85.0-dev.0.20260825072537-93e31b48545e | Apache-2.0 |
| google.golang.org/protobuf | v1.36.12 | BSD-3-Clause |
| gopkg.in/natefinch/lumberjack.v2 | v2.2.1 | MIT |
| gopkg.in/yaml.v3 | v3.0.1 | Apache-2.0 |
| moul.io/http2curl/v2 | v2.3.0 | Apache-2.0 |
| rsc.io/qr | v0.2.0 | BSD-3-Clause |
| sigs.k8s.io/yaml | v1.6.0 | Apache-2.0 |
