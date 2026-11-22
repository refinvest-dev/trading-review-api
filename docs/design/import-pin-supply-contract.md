# Import pin 공급 payload 계약 V1

상태: **Go 공급 파일의 기술 계약을 고정했다(2026-11-21)**. [ADR-0003](../adr/0003-manifest-backed-import-pins.md)과
[ADR-085 적용](import-pin-policy-adoption.md)을 따른다. 후속 [Go provider 격리 구현](../architecture/33-import-pin-provider.md)은 전체 Schema/예산/신뢰 검증과 in-process Create 연결까지다. 실제 승인 profile·운영 DB/Compute 수용은 아직 없다.
[신뢰·검증 순서](import-pin-release-verification.md)와 [정적 검증 기록](../../engineering/IMPORT_PIN_SUPPLY_CONTRACT_REVIEW.md)을 함께 읽는다.

## 파일 구성과 checksum

| 파일 | Schema | 역할 |
|---|---|---|
| manifest | [기존 envelope V1](import-pin-manifest-v1.schema.json) | default·policy→profile 선택의 단일 근거 |
| evidence | [evidence V1](import-pin-evidence-v1.schema.json) | profile/policy·원 pin·terms·실행물/검증 보고서 결속 |
| terms | [terms V1](import-pin-terms-v1.schema.json) | 지원 catalog 전체의 actual descriptor |
| release binding | [release V1](import-pin-release-v1.schema.json) | 완성된 manifest와 모든 profile의 evidence/terms 참조를 배포 단위로 결속 |

release binding은 세 업무 공급물에 덧붙인 배포 제어 metadata다. 새 업무 Aggregate·서비스/DB registry가 아니다.
공개 request/response·Session VersionSet·input/result hash에는 이 envelope를 넣지 않는다.
모든 artifact SHA-256은 **배포된 원 UTF-8 bytes 전체**에 대해 lowercase hex로 계산한다. BOM/중복 key/잘못된 UTF-8/단독 surrogate/trailing JSON은 거절한다.
LF/CRLF·공백·마지막 newline도 byte checksum에 포함한다. artifact 안에 자기 자신의 byte SHA 필드를 넣지 않는다.

검증한 pin의 hash는 ADR-085 projection/JCS에 따른다. 위 원문 SHA, Compute의 flat version hash·instrument terms hash와 서로 교환하지 않는다.
[기존 구조 예시](import-pin-manifest-example.json)는 그대로 유지한다. 신규 [결속 예제](../../scripts/testdata/import-pin-supply/README.md)는 별도의 synthetic 정적 fixture다.

## evidence

| 필드 | 정확한 의미 |
|---|---|
| schemaVersion | JSON integer literal `1`. `1.0`, `1e0`, bool 거절 |
| evidenceID / profileID | 1~100 ASCII `[A-Za-z0-9][A-Za-z0-9._-]*`; profileID는 manifest의 원 대상과 exact 일치 |
| pinHashSpecificationVersion | `TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1` |
| policy | manifest의 같은 profile의 5개 policy와 exact 일치. 기존 Schema를 참조하며 별도 policy override 없음 |
| versionSetJSON | outer decode 뒤 원 문자열의 UTF-8 bytes가 manifest와 exact 일치. 의미만 같은 재직렬화도 원문 결속을 대신하지 않음 |
| termsSnapshot | `{snapshotID, sha256}`. 실제 terms envelope의 ID와 원 byte SHA에 연결 |
| buildBindings | producerArtifactSha256·readerArtifactSha256·computeArtifactSha256, 각각 실행물/immutable image artifact의 실제 SHA-256 |
| supportReportSha256 | 별도 검증 경로가 승인한 불변 지원 보고서의 원 byte SHA. 값의 존재만으로 승인하지 않음 |

buildBindings는 nested pin의 semantic `implementationDigest`와 별개다. 한 Go 실행물이 producer/reader를 겸하면 같은 실제 digest를 두 역할에 명시할 수 있다.
현재 Compute registry의 semantic digest는 [문자열에서 계산한 값](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/trading_review/versions.py)이다.
그 값을 실행 image/binary의 digest로 복사하지 않는다. 보고서는 semantic version/digest와 실제 실행물의 지원 관계를 입증해야 한다.
서로 다른 두 semantic digest를 가진 synthetic pin이 현재 단일 digest bridge에서 실행된다고 가정하지 않는다.

evidence에는 완성 manifest/release byte SHA를 넣지 않는다. support report도 자신을 참조하는 evidence/manifest/release의 최종 byte SHA를 요구하지 않는다.
report가 검증한 policy·pin·terms·build를 먼저 고정하고, `report → evidence → manifest → release` 순서로 원 bytes를 확정한다.
Schema의 unknown field 거절은 이 순환 commitment 방지에도 적용한다.

## terms snapshot과 기존 wire

| 필드 | 계약 |
|---|---|
| schemaVersion / snapshotID | literal 1 / 위 ASCII ID 규칙. 같은 ID에 다른 내용을 재사용하지 않음 |
| scope | venue=`BINANCE`, productFamily=`LINEAR_PERPETUAL`, positionMode=`ONE_WAY`. 초기 공급 범위의 metadata |
| instruments | 1~128개. instrumentId 유일. **전체** ID→instrumentTermsVersion 집합이 pin의 terms map과 exact 일치 |
| instrumentId / venueSymbol | 각각 1~200 Unicode scalar, trim/control 보정 없음 |
| settlementAsset | 1~100 scalar. USDT로 상수화하지 않음 |
| quantityStep / priceTick / contractMultiplier | 1~100 ASCII 문자, `0` 또는 선행 0 없는 정수와 선택 소수부. 값은 0보다 큼. 부호·지수·공백·JSON number 거절 |
| settlementPrecision | JSON integer literal, 0~100 |
| instrumentTermsVersion | 1~200 scalar, 불변 version ID. latest/current·앞뒤 공백·control 거절 |

이는 **V1 공급 파일의 기술 상한**이다. 기존 Compute DTO의 허용 범위나 public 오류를 변경하지 않는다.
실제 catalog가 상한을 넘으면 값을 자르거나 current/subset으로 대체하지 않고, 명시적인 공급 계약 변경과 실제 Compute 수용을 거친다.
숫자 문자열을 float/정규화된 Decimal 출력으로 바꾸지 않는다. `0.0100`과 `0.01`은 수학적으로 같아도 원 terms의 표현을 바꾸지 않는다.
instrument ID·symbol·asset은 nonempty이며 앞뒤 공백/control을 거절하되 Unicode 정규화·대소문자 변환·ASCII-only 변환은 하지 않는다.

wire는 각 instruments 항목의 **8개 필드 그대로**다. envelope의 schemaVersion/snapshotID/scope는 전송하지 않는다.
scope가 현재 [InstrumentDescriptor 기본 venue/product](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/trading_review/model.py)와 맞는지 확인한다.
[현 transport](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/api/schemas/trading_review_jobs.py)의 field name과
[변환/decimal codec](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/trading_review/decimal.py)을 따른다.
배열 순서는 보존한다. map 비교는 순서 대신 exact key/value를 비교한다. 이 projection은 Compute 요청 전체의 수용/계산 검증 증거가 아니다.

## release binding

| 필드 | 계약 |
|---|---|
| schemaVersion / releaseID | literal 1 / 위 ASCII ID 규칙 |
| manifestSha256 | 배포에 포함된 완성 manifest의 원 byte SHA |
| profiles | 1~16개, profileID 유일. manifest 전체 profile 집합과 exact 일치 |
| profiles[].approvalEvidenceSha256 | 같은 manifest profile의 evidence SHA와 exact 일치 |
| profiles[].termsSnapshot | 같은 evidence의 `{snapshotID,sha256}`와 exact 일치 |

release 파일은 default·policyBindings·build override를 제공하지 않는다. 모든 profile을 검증하며 기본 profile만 골라 나머지 오류를 무시하지 않는다.
같은 content SHA는 공유할 수 있다. 한 release 안에서 같은 snapshotID/evidenceID가 서로 다른 SHA를 주장하면 거절한다.
snapshotID가 달라도 같은 `(instrumentId, instrumentTermsVersion)`은 decimal 원문을 포함한 8개 descriptor 필드가 exact 일치해야 한다.
배포 이력 전체에서 ID 불변성은 신뢰된 공급 pipeline/audit가 검증할 조건이며 이 정적 fixture 검사가 과거 release 목록을 조사한 것은 아니다.
누락/미참조 artifact·dangling 참조도 거절한다. 참조는 SHA/ID이며 임의 URL·파일 경로로 해석하지 않는다.

## 자원 예산과 읽기 책임

root=1, object/array마다 +1로 container depth를 센다. string에 들어 있는 VersionSet JSON은 별도로 검사한다.
Schema maxLength는 Unicode scalar이며 아래 UTF-8 byte 한도를 대신하지 않는다. 모든 한도를 동시에 만족해야 한다.
implementationDigest는 version ID의 200-scalar 상한과 구분한다. nonempty exact text·원 pin의 32 KiB 한도를 적용하며 실제 digest/Domain·지원 승인은 별도다.

| 대상 | 원문 byte 상한 | depth / 개수·문자열 |
|---|---:|---|
| manifest | 262144(256 KiB) | depth 4, profiles/bindings 각각 1~16, [기존 세부 계약](import-pin-manifest.md#초기-자원-제한) 유지 |
| evidence | 65536(64 KiB) | depth 2, profile당 하나 |
| terms | 262144(256 KiB) | depth 3, instruments 1~128 |
| release binding | 32768(32 KiB) | depth 4, profiles 1~16 |
| decoded versionSetJSON | 32768(32 KiB) | depth 3, nonempty terms map 최대 128, version/key 1~200 scalar |
| 한 snapshot의 고유 공급 artifact | 합계 2097152(2 MiB) | release 1 + manifest 1 + evidence 최대 16 + terms 최대 16 = 최대 34개 |

동일 SHA의 bytes는 합계에 한 번만 센다. 외부 build/report 원문은 이 metadata loader가 무제한으로 읽는 파일이 아니며 독립 검증 경로가 관리한다.
report/build 검증의 I/O·크기·서명/출처 운영이 준비되지 않았으면 실제 배포 gate는 열리지 않는다.
loader는 허용된 read-only 공급 경로에서 제한+1 byte 읽기, Close, timeout/cancellation을 보장하고 parse 전에 byte/depth 초과를 거절한다.
한 snapshot 전체와 참조 관계를 검증한 뒤 불변 값으로 공개한다. 중간 성공·부분 교체·request마다 current 재읽기는 없다.
request의 준비 값은 검증한 snapshot의 선택 profile/원 artifact를 참조하며 동시 요청 수만큼 전체 2 MiB를 복제하지 않도록 설계한다.
이 수치는 원문 예산이다. decode/map/copy overhead·동시 보유 snapshot·실제 heap/처리량을 측정한 상한이 아니다.

## 정적 검증과 구현 경계

[검사기](../../scripts/verify-import-pin-supply.py)는 고정 synthetic fixture의 원 bytes/Schema/참조·hash·terms projection을 검증한다.
[회귀 사례](../../scripts/test-import-pin-supply.py)는 외부 anchor/build/report 입력이 맞지 않으면 거절되는지와 byte/depth/개수 경계를 확인한다.
이 Python 도구를 Go runtime dependency나 실제 release 승인기로 사용하지 않는다. provider/hasher/SQL·운영 trust 공급 구현은 후속이다.
기존 Session replay는 현재 release/trust/build/report·actual terms 가용성을 다시 요구하지 않는다.
원 읽기 metadata 손상·형식 미지원·신규 미지원·실행 미지원은 [기존 실패 경계](import-pin-artifact-supply.md#내부-오류와-자원-계약)를 유지한다.
