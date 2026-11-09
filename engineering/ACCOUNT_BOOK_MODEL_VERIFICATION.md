# Account/Book 모델·Snowflake 기반 검증

구현/검증 기간: 2026-11-08~09. base Go main `b0f1e548069d868013a3bd930c2c6cf15b2f8511`, context `8aaebfd638bec8c6463250436fe41dd1acb42865`.
상태: Domain 모델·기술 ID allocator의 검증. creation Store/HTTP·실제 DB 이관·배포 완료가 아니다.

## 실제 구현

- [Account/Book 모델](../docs/architecture/27-account-book-models.md): 명시 ID/시간, New/Restore/private validate,
  candidate rename/no-op·version 보존·Snapshot pointer 복사, 기존 Scope 읽기 정책 유지.
- [Snowflake ADR-0002](../docs/adr/0002-durable-snowflake-allocation.md): node별 durable 상태·fresh DB clock·commit 이후 ID 반환.
- IANA 이름 598개를 Go 1.27.3 SDK에서 고정했다. [생성 도구](../scripts/update-timezone-names.py)는 이름만 읽으며 runtime I/O는 없다.
- 운영 node·legacy seed·metadata table의 migration/runtime wiring은 미적용이다. 빈 table을 기존 데이터에 안전하다고 승인하지 않았다.

## 실제 실행한 검사

portable Go 1.27.3/Windows, CGO_ENABLED=0, GOPROXY=off/GOSUMDB=off.

```sh
gofmt -w <이번 변경 Go 파일>
go build ./cmd/...
go vet ./...
go test -count=1 -timeout=90s -json ./internal/modules/tradingrecord/internal/domain/... ./internal/architecture ./internal/platform/identity -run 'Test(Pure|Production|Forbidden|Domain|Account|Book|Name|Timezone)'
go test -count=1 -timeout=3m -json ./internal/platform/identity
python scripts/update-timezone-names.py --goroot <Go-SDK-root> --check
```

format/build/vet PASS. 순수 검사 pass event 56개/말단 52개, skip 0.
PostgreSQL 명령은 총 9개 PASS(같은 순수 3개 포함); 실제 DB 시나리오는 6개이며 skip 0.
두 명령의 겹치는 테스트를 합쳐 서로 다른 테스트 수로 보고하지 않는다.

| 실제 PostgreSQL 검증 | 결과 |
|---|---|
| 다른 connection에서 반환 ID의 state 관측·새 allocator/pool 재생성 | commit 상태 일치·이전 ID보다 증가 |
| 같은 node, 두 pool, 32 goroutine의 64개 발급 | 중복/유실 0 |
| 미래 high-water state·누락 schema | 역행 오류/Unavailable, 반환 ID 0, 자동 table/fallback 없음 |
| 중첩 Runner·다른 pool Runner | 거절, 반환 ID 0 |
| row lock + 75ms caller deadline·취소 | 실제 Context 만료·ID 0, cleanup 실패 관측 시 ErrUncertain 우선, 같은 allocator/pool로 복구 |
| deferred FK로 allocation commit 실패 | ID 0·state row rollback, 제약 해소 후 발급 |

순수 vector는 Core 호환 epoch/node/sequence·int64 최대값·범위·sequence 소진을 확인했다.
UNKNOWN/cleanup 우선순위·raw 원인 숨김은 순수 분류 검사이며 이 allocator의 실제 네트워크 commit-UNKNOWN
주입을 수행한 것은 아니다. 기존 Runner 장애 검증을 운영 수용 완료로 확대하지 않는다.
이전 JVM 모델과 Unicode 길이/tzdb catalog 차이, metadata 저장 precision은 실제 인계 compatibility에 남겨둔다.

## DB·운영 안전 범위

기존 helper가 loopback/refinvest_integration을 확인하고 무작위 `tr_tx_*` 소유 schema만 생성·정리했다.
새 table은 그 fixture 안에만 만들었다. public table/회원 데이터·Object/key·migration/baseline을 변경하지 않았다.
개인 .env는 hash로 보존을 확인한다. Linux 전체 PostgreSQL/race는 PR CI에서 별도 확인한다.
현재 API probe/ownerquery·Worker standby는 그대로이며 business route·ID 발급 runtime 등록은 없다.

## 전체 CI에서 확인한 기존 취소 경합

기존 Member authority 실험은 HTTP 응답이 caller 취소와 겹칠 때 header/body 검증의 직접 ErrUnavailable
반환이 취소를 가릴 수 있었다. 실험 Client.Check의 반환 경계에서 현재 caller Context를 확인하고
취소된 요청의 Decision을 비운다. production 인증·DRAFT 계약/키 정책을 활성화하지 않는다.
네트워크 없는 header/body 재현은 원본 코드에서 실패했고 수정 후 10회 반복 PASS다.
기존 실제 TLS cancellation/RPC budget·handler join 검사도 3회 반복 PASS다. 실행 명령:

```sh
go test -count=10 -run TestCallerCancellationWinsResponseValidationRace ./experiments/memberauthority/internal/authority
go test -count=3 -run TestCancellationAndRPCBudgetJoinCooperativeRequest ./experiments/memberauthority
```

## T04/T05: 값 표현의 로컬 비교 증거

상태: **표준 라이브러리·source 검증식 비교**. Core `6a4f11ca1228a803c9b1eccf334eaa2220ee3551`,
Go `70eb89c7c88bf4880cf3366302f9d0a0e16a6f70`의 식을 대조했다. Core Controller/Bean Validation/JPA,
Go HTTP/Domain New/Restore 전체를 호출한 검증이나 DB round-trip·target DB audit는 아니다.
비교 harness는 integration의 로컬 전용 .integration-data 아래에서 실행했으며 이 PR의 CI에 편입하지 않았다.
아래 재현 입력·표현식과 기존 source의 순수 테스트로 범위를 구분한다.

| 실행 환경 | 확인한 값 |
|---|---|
| Java | 25.0.1+8-LTS-27, JDK tzdb 2025b |
| Go | go1.27.3, frozen SDK catalog 598 names |
| 로컬 Compute venv | Python 3.11.5, tzdata package 2026.3, TZPATH=[] |
| 이름 catalog hash | f19bc5fd1c91d82ab3385221111534039d5d703397f9a71e5c20678720992738 |

### 실행한 비교

- 기존 `go test -json -count=1 -run '^TestPure' ./internal/platform/identity`: top-level 순수 테스트 3개 PASS,
  skip/fail 0. Core 호환 vector·범위·UNKNOWN/cleanup 우선·생성 자원 검증이며 DB 연결/seed/부하 테스트가 아니다.
- `python scripts/update-timezone-names.py --goroot <명시한 Go SDK> --check`: 기존 catalog와 SDK 일치.
- synthetic 이름 13개의 Java `.length()`/codePointCount와 Go rune/UTF-8/NUL 검증식 결과를 비교했다.
  빈 값, ASCII 100/101, 공백, 한글 100, 이모지 50/51/100/101, e+combining 50/51, é 100, NUL 포함 값이다.
- metadata 8개 입력에서 Core의 `plusNanos(500).truncatedTo(MICROS)`와 Go Time.Round(Microsecond)의
  epoch second/nanos 결과가 같았다. 실제 JDBC/pgx/DB 저장 정밀도나 첫 HTTP 응답과 replay는 측정하지 않았다.
- JSON 8개 동작에서 legacy encoding/json Decoder.DisallowUnknownFields/json.Valid의 결과와 decode 후
  UTF-8/NUL/rune 조건을 관측했다. permissive decoder의 관측 성공이 신규 입력 정책의 승인/성공은 아니다.

| 이름 예 | Java UTF-16 units | Go runes | Core 이름 길이식 / Go 값 검증식 |
|---|---|---|---|
| 이모지 50개 | 100 | 50 | 허용 / 허용 |
| 이모지 51개 | 102 | 51 | 거절 / 허용 |
| 이모지 100개 | 200 | 100 | 거절 / 허용 |
| a+NUL+b | 3 | 3 | 길이식 허용 / NUL 거절 |

Core DTO의 @NotEmpty/@Size와 Domain .length, DB 제약까지 실제 HTTP 경로에서 함께 확인해야 한다.
이 표는 Spring 전체 validation·DB insert 결과를 관측한 것이 아니다. trim/NFC/NFD·grapheme 길이를 도입하지 않았다.

| UTC 입력 | 반올림 관측 |
|---|---|
| 2026-11-10T12:34:56.123456499Z | .123456 |
| 2026-11-10T12:34:56.123456500Z / .123456999Z | .123457 |
| 2026-11-10T12:34:56.999999499Z | .999999 |
| 2026-11-10T12:34:56.999999500Z | 다음 초 |
| 2026-11-10T23:59:59.999999500Z | 다음 날 |
| 1969-12-31T23:59:59.999999500Z | Unix epoch |
| 9999-12-31T23:59:59.999999500Z | year 10000; Go MarshalJSON 실패 |

Time.Round(0)은 이 입력의 nanos를 유지했다. parent 원시각 .123456700, child 원시각 .123456900에서는
child가 실제 원 parent보다 뒤지만, parent를 .123457로 저장한 값보다는 앞이다. 이는 추가 parent createdAt 비교의
정밀도 반례이며 현재 Domain/API가 실제로 반환한 오류를 측정한 테스트는 아니다.

| JSON 입력 종류 | legacy decode/json.Valid | 대체 문자 관측·decode 후 값 검증식 |
|---|---|---|
| 일반·올바른 surrogate pair | 허용 | 손상 대체 없음·허용 |
| 단독 high/low surrogate escape | 허용 | U+FFFD로 대체·허용 |
| 원래 잘못된 UTF-8 byte 0xff | 허용 | U+FFFD로 대체·허용 |
| escaped NUL | 허용 | NUL 값 검증에서 거절 |
| literal backslash+u+d800 텍스트 | 허용 | 대체 없음·허용 |
| 정상 U+FFFD 문자 | 허용 | 원래 유효 문자·허용 |

raw UTF-8 검사만으로 ASCII surrogate escape를 거를 수 없고, decode 후 모든 U+FFFD를 거절하면 정상 입력도
거절한다. strict ingress가 필요한 이유이며 새 decoder/라이브러리를 선택·구현하지 않았다.

### 이름 catalog 비교: 규칙/배포 검증과 구분

Go 598개, JDK 604개, 로컬 Compute 598개이며 Go/로컬 Compute 집합은 같았다. JDK/Go 공통은 591개다.
JDK 전용 13개는 SystemV/AST4, AST4ADT, CST6, CST6CDT, EST5, EST5EDT, HST10, MST7, MST7MDT,
PST8, PST8PDT, YST9, YST9YDT(각각 SystemV/ 접두어)이고, Go 전용 7개는 EST, Factory, GMT+0, GMT-0,
HST, MST, ROC다. 이름 존재는 tz rule 동등성·운영 Compute 버전·기존 저장값 호환성의 증거가 아니다.
단순 intersection/alias 치환·SDK 자동 확장·UTC fallback을 적용하지 않았다. 실제 deployment의 TZPATH/package와
historical DST/offset·기존 stored alias/semantic fingerprint는 별도 검증해야 한다.

표현식 근거: [Java String.length](https://docs.oracle.com/en/java/javase/25/docs/api/java.base/java/lang/String.html#length()),
[Go JSON Unmarshal](https://pkg.go.dev/encoding/json#Unmarshal). 기존 source의 실제 허용/정책 채택·생성 API 연결은
별도 gate이며 여기서 raw 거래/source/hash 시각·기존 ID/createdAt·catalog를 수정하지 않았다.
