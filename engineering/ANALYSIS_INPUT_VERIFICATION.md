# 분석 입력 artifact·identity(F1) 격리 구현 검증

[Analysis 첫 구현 단위](../docs/design/analysis-first-unit.md)의 F1이다(2026-12-21). 발행된 V2 Revision에서 분석 입력
두 파일과 `analysisConfigHash`·`analysisInputHash`를 만든다. 채택된 ADR-069·070만 쓴다.
**F1-A04는 Compute main `4da0c9a`에서 통과한다**(2026-12-22 재실행). 조건에 적힌 `a1c3e52`는 파일을 거절했고
[compute-api#136](https://github.com/refinvest-dev/compute-api/pull/136)이 고쳤다. job API·Worker를 거친 확인은 아니다. [F1-A04](#f1-a04-compute-입력-검증)를 본다.

Main·HTTP·Worker·migration·설정에는 연결하지 않았다. Run·Dispatch·멱등 key, artifact 저장·grant, Compute 호출은 없다.
V2 선택도 켜지 않았다. 테스트가 V2 pin으로 Revision을 만든다.

## 구현

| 위치 | 내용 |
|---|---|
| [`platform/canonicaljson`](../internal/platform/canonicaljson/canonicaljson.go)·[`platform/ianazone`](../internal/platform/ianazone/ianazone.go) | tradingrecord의 canonical JSON과 IANA 이름 검증을 동작 변경 없이 옮김 |
| [`contract/analyticsrevision`](../internal/modules/tradingrecord/contract/analyticsrevision/revision.go) | 발행 V2 Revision의 header·record·근거 참조·engine input을 page로 읽는 공개 contract |
| [`application/analyticsrevision`](../internal/modules/tradingrecord/internal/application/analyticsrevision/reader.go)·[PostgreSQL Reader](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/analyticsrevision/reader.go) | page 하나가 Tx 하나. 매 statement에서 owner·활성 Account/Book·ACCEPTED Session·삭제 대기·tombstone 확인 |
| [`NewAnalyticsRevisionReader`](../internal/modules/tradingrecord/analytics_revision.go) | Record 쪽 조립 API |
| [`input/internal/domain`](../internal/modules/analysis/input/internal/domain/identity.go) | `AnalyticsInputIdentityV1` |
| [`analysis/internal/domain`](../internal/modules/analysis/internal/domain/config.go) | `InternalAnalysisConfig`·`InternalAnalyticsVersionSet`(접수와 공유하며 이 위치로 옮김) |
| [`input/internal/application`](../internal/modules/analysis/input/internal/application/build.go) | 두 파일을 쓰면서 size·SHA-256 계산, Revision의 hash·count 재검증 |
| [`input.NewBuilder`](../internal/modules/analysis/input/input.go)·[`contract/analyticsinput`](../internal/modules/analysis/contract/analyticsinput/input.go) | Analysis 쪽 조립·공개 타입 |

## 규칙

- Config와 VersionSet은 property가 빠지거나 더 있거나 null이면 거절하며 기본값을 채우지 않는다. 기간 끝은 `Z`로 끝나는
  UTC이고 소수 초는 6자리 이하에 끝 0이 없어야 한다.
- `versionSetHash`는 계산하지 않고 받은 값을 형식만 확인해 VersionSet 전체와 함께 hash한다.
  `implementationDigest`를 배포 값과 비교하지 않는다. 둘 다 접수 범위다.
- 다시 계산해 저장 값과 비교하는 것: `manifestHash`, `canonicalRecordSetHash`, `ledgerContentHash`, 보충 section hash,
  record·ReviewUnit 수, manifest의 capability와 ReviewUnit ID. 하나라도 다르면 결과를 주지 않는다.
  보충 section hash 확인은 Core 입력 조립에는 없는 추가 검사다.
- 근거 참조는 record 하나에 한 행이다([정본](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md)).
- record는 page 단위(기본 500, 최대 1000)로 읽고 읽는 사이에 파일을 쓴다. Tx를 page 사이에 열어 두지 않는다.
- 마지막 page 뒤에 header를 다시 읽어 그 사이의 삭제·비활성을 거절한다.
- 오류가 나면 writer에는 일부 byte가 남을 수 있다. 호출자는 버려야 하며 Result는 비어 있다.
- `internal/architecture`는 업무·Domain 계층이 `platform`의 `canonicaljson`·`ianazone`·`strictjson`만 쓰도록 허용한다.
  세 package가 표준 library만 import하는지도 검사한다([의존 규칙](../docs/architecture/10-dependency-rules.md#허용-import)).

## 결과

실행 환경: Windows 11, Go 1.27.4, 이 작업용으로 새로 만든 PostgreSQL 17.6 cluster의 loopback `refinvest_integration`.
`-race`와 Linux CI는 실행하지 않았다.

| ID | 판정 | 증거 |
|---|---|---|
| F1-A01 | 통과 | [`TestAnalyticsInputReproducesTheFixedVector`](../internal/modules/analysis/input/input_test.go): 고정 vector의 config hash·input hash·두 파일의 size·SHA-256이 같다. vector의 표본을 Revision 읽기 대역으로 공급했고, 정본에 없는 보충 section hash는 테스트가 계산했다 |
| F1-A02 | 통과 | [`TestParseConfigRefusesEveryOtherShape`](../internal/modules/analysis/internal/domain/config_test.go): 모든 깊이의 누락·null·추가, minimum 0·음수·소수·문자열·안전 범위 초과, 기간·timezone·enum·중복 property. VersionSet도 같은 방식 |
| F1-A03 | 통과 | [통합 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/analytics_input_test.go): Compute serializer가 쓴 payload를 Go가 V2로 발행(record 7, 근거 snapshot 3, ReviewUnit 1). 파일에서 두 hash를 다시 계산해 저장 값과 같고, record는 `recordId` 순이며 수가 count·Revision 구성원 수와 같다 |
| F1-A04 | `4da0c9a` 통과(`a1c3e52`는 실패) | 아래 [F1-A04](#f1-a04-compute-입력-검증) |
| F1-A05 | 통과 | V1 Revision, record·manifest·보충 행 변조, 보충 행 삭제, 다른 owner, 없는 Revision, Account·Book 비활성/삭제 대기, Session 비승인/삭제 대기, tombstone 3종을 거절한다. 각 상태를 읽기 전·첫 record page 뒤·마지막 page 뒤에 적용해도 결과가 없다 |
| F1-A06 | 통과(기록: `4da0c9a` 수용, `a1c3e52` 거절) | ReviewUnit 0개 V2에서 두 파일을 만든다. 입력은 Compute serializer payload가 아니라 unit을 뺀 합성 oracle에 producer 이름을 붙인 것이다 |
| F1-A07 | 통과 | 같은 Revision을 page 크기 1·3·기본값으로 다시 만들어 두 파일·identity·hash의 byte가 같다 |
| F1-A08 | 통과 | page 2로 record 7개를 2·2·2·1로 읽고 record page 사이에 ledger 파일이 늘어난다. page 크기 0·1001은 거절한다. import boundary test와 기존 정규화 vector 테스트 통과 |

Core 입력 조립과의 byte 비교(선택)는 하지 않았다.

## F1-A04 Compute 입력 검증

입력은 두 가지다. 둘 다 정규화가 쓰는 이름(`CANONICAL_TRADING_RECORD_V1`·`FUTURES_POSITION_EPISODE_V1`·
`TRADING_RECONCILIATION_MANIFEST_V1`)을 가지며 통합 테스트가 파일의 세 이름을 확인한다.

| 입력 | 내용 |
|---|---|
| `producer-names` | Compute serializer payload를 Go가 발행(record 7, ReviewUnit 1) |
| `producer-names-no-review-unit` | 합성 V2 oracle에서 unit을 뺀 것(record 6, ReviewUnit 0) |

`git archive`로 꺼낸 Compute source에 이 파일을 넣고
[`check-analysis-input-compute.py`](../scripts/check-analysis-input-compute.py)를 `--diagnose` 없이 실행했다.

| Compute | 결과 |
|---|---|
| `a1c3e52` | 두 입력 모두 `adapt_inputs`에서 `VERSION_INCOMPATIBLE` |
| `644f2f4` | 두 입력 모두 identity·VersionSet·입력 검증과 Metric 계산 3개 완료 |
| `4da0c9a`(main) | 위와 같음 |

`4da0c9a`는 [compute-api#136](https://github.com/refinvest-dev/compute-api/pull/136)의 merge commit이며 file tree가 `644f2f4`와 같다. 이 행의 입력은 Go main
`0b8bcb2`에서 `-run TestAnalysisInput`으로 다시 만들었다.

`a1c3e52`의 [`analytics_input.py`](https://github.com/refinvest-dev/compute-api/blob/a1c3e52/src/refinvest/application/analytics_input.py)는
세 가지가 정규화 출력·정본과 맞지 않았고 `644f2f4`(앞 commit `c778228` 포함)가 고쳤다.

| `a1c3e52`의 요구 | 실제 값 | 수정 |
|---|---|---|
| `canonicalSchemaVersion`=`CANONICAL_V1`, `reviewUnitSchemaVersion`=`REVIEW_UNIT_V1` | [정규화](https://github.com/refinvest-dev/compute-api/blob/a1c3e52/src/refinvest/trading_review/versions.py)는 `CANONICAL_TRADING_RECORD_V1`·`FUTURES_POSITION_EPISODE_V1` | 정규화 이름 묶음과 고정 vector의 짧은 이름 묶음을 각각 통째로만 수용 |
| `manifestVersion`=`MANIFEST_V1` | 정규화는 `TRADING_RECONCILIATION_MANIFEST_V1` | 위 묶음에 포함 |
| `counts.sourceEvidenceSnapshotCount` = 근거 참조 행 수 | [정본](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md)은 서로 다른 `snapshotId` 수, 참조는 record마다 한 행(실측 3과 7) | count가 참조된 서로 다른 snapshot 수 이상이면 수용 |

Go는 값을 바꿔 맞추지 않는다. 확인한 것은 Compute의 검증·계산 함수를 직접 호출한 결과이며 job API·Worker를 거치지
않았다. Compute 배포 상태는 확인하지 않았고, Go에는 분석 접수·Compute 제출이 없다.

**정정(2026-12-22).** 2026-12-21 기록은 schema 이름을 배포 값으로 바꾼 입력도 시험했다고 적었으나 사실이 아니었다.
테스트가 Run의 VersionSet을 바꿨는데 Reader는 Revision의 VersionSet을 읽어, 입력 네 개 모두 합성 이름
(`CANONICAL_V1`·`REVIEW_V1`)이었다. 당시 이름 불일치는 source를 읽어 판단한 것이고 실행으로 구분하지 못했다. 지금은
Run을 Compute에 보내기 전에 이름을 바꿔 발행 code가 Revision에 옮기게 하고, 파일의 이름을 테스트가 확인한다.

통합 테스트는 V2 발행 fixture를 그대로 쓰려고 tradingrecord의 테스트 package에 두었고, 테스트 code에서만
`analysis/input`을 import한다. production code의 `tradingrecord → analysis` 금지는 그대로다(경계 검사는 `_test.go`를 보지 않는다).
통합 테스트의 import profile은 합성 schema 이름을 고정하므로 분석 입력 테스트만 위 방식으로 이름을 바꾼다.

### 저장소 검사

| 검사 | 결과 |
|---|---|
| `gofmt`(변경 파일), `go build ./cmd/...`, `go vet ./...`, `go mod tidy` | 통과. module 파일 변경 없음 |
| `internal/architecture`, `internal/modules/analysis`, tradingrecord domain·application, `platform` | 통과 |
| PostgreSQL 통합 `accountcreate`·`bookcreate`·`importcreate` | package를 하나씩 실행해 통과 |
| PostgreSQL 통합 `bookdeletion` | 첫 전체 실행에서 실패한 5개를 다시 실행해 통과. package 전체의 단독 재실행은 하지 않았다 |
| `internal/bootstrap` | **로컬 실패**. loopback listen 오류(`os_error_code` 10014 계열)가 실행마다 다른 테스트에서 났다. 변경 전 main(`8cc8c24`)과 같은 source에서도 같은 오류가 났다 |

첫 `go test ./...`(package 병렬)는 위 통합 package와 `bootstrap`에서 timeout·listen 실패가 있었다. 병렬 부하를 원인으로
추정하지만 분석하지 않았다. `importcreate`는 로컬에서 package 하나에 약 7분이 걸린다. 변경 전 main의 CI 실행은 97초였고 `-timeout=5m` 안이다.

2026-12-22의 테스트 수정(production code 변경 없음) 뒤에는 `importcreate` package 전체, `go vet ./...`,
`internal/architecture`, `internal/modules/analysis`를 다시 실행해 통과했다. 그 전의 일부 실행에서
`TestResultV2RowsAndReferencesAreRefused/other_schema_version`이 한 번 실패했고(원인 출력은 남기지 않았다)
이어진 세 번의 실행에서는 통과했다.

## 재현

```powershell
$env:TRADING_REVIEW_TEST_DATABASE_URL = "<loopback refinvest_integration>"
```

```powershell
$env:TRADING_REVIEW_ANALYSIS_ARTIFACT_DIR = "<빈 임시 디렉터리>"
```

```powershell
go test -count=1 -run TestAnalysisInput ./internal/modules/tradingrecord/tests/integration/importcreate/
```

```powershell
<Compute python> -I -B scripts/check-analysis-input-compute.py <빈 임시 디렉터리> <판정할 Compute commit의 src>
```

## 남은 것과 한계

- F1-A04: Compute job API·Worker를 거친 확인과 배포 확인. 고정 vector·OpenAPI 예시의 짧은 schema 이름을 정규화
  이름과 맞출지는 Context가 정한다.
- page 조회는 keyset이지만 `recordId` `COLLATE "C"` 정렬을 받쳐 주는 index가 없어 page마다 Revision 구성원 전체를 읽는다.
  record 수가 큰 Revision의 비용은 측정하지 않았다. migration은 추가하지 않았다.
- record는 나눠 읽지만 manifest(ReviewUnit·allocation 포함)와 ReviewUnit ID는 한 번에 메모리에 둔다.
- 근거 참조의 `coreArtifactId`·행 번호·행 hash는 Revision이 보관하는 hash에 들어 있지 않아 형식과 행 수만 확인한다.
- 정렬은 정본대로 UTF-16 순서를 요구한다. DB의 `COLLATE "C"` 순서가 이와 다른 ID(보조 평면 문자와 U+E000~U+FFFF 혼용)는
  `ErrIntegrity`로 거절한다.
- 마지막 확인 뒤의 삭제는 막지 않는다. artifact를 저장하거나 Run을 접수하는 단계가 자기 Tx에서 다시 확인해야 한다.
- `timezoneDatabaseVersion`은 빈 값만 거절하며 실행 환경의 tzdb와 비교하지 않는다.
- 운영 DB·role, 실제 Core·Compute 연결, 성능은 확인하지 않았다.
