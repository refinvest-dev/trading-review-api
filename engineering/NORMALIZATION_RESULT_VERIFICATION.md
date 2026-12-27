# Normalization 결과 수신·staging·독립 검증 격리 구현 검증

[Go Normalization Worker 인수 설계](../docs/design/normalization-worker/go-takeover-plan.md)의 S4다.
[S3](NORMALIZATION_POLL_VERIFICATION.md)가 `RESULT_READY`로 남긴 dispatch의 결과를 내려받아 staging 행에 저장하고,
저장한 행에서 count와 hash를 다시 계산한다. 검증을 통과한 stage를 `VALIDATED`로 남기며 **발행과 ACK는 하지 않는다.**
**Worker Main 모드와 설정 key는 없고 실제 Compute를 호출한 적이 없다.**

아래는 S4 시점의 기록이다. 이후 [S5](NORMALIZATION_PUBLICATION_VERIFICATION.md)에서 같은 tick이 검증에 이어 발행까지
하며, `VALIDATED` 보관은 발행을 보류할 때만 남는다.

대조 기준: Context `0054ec2`, Core `fca3440`, Compute `a1c3e52`.

## 구현

| 위치 | 내용 |
|---|---|
| [`normalization/internal/application`](../internal/modules/tradingrecord/normalization/internal/application/receive.go) | 선점 → scope 확인 Tx → Tx 밖 descriptor 조회·download·parse → lease를 잠근 batch 저장 Tx → 재검증 → 상태 기록 Tx |
| [`normalization/internal/domain`](../internal/modules/tradingrecord/normalization/internal/domain/result.go) | 결과 정본 형식(ADR-066)과 저장 행의 재검증. V1만 |
| [`adapter/postgres`](../internal/modules/tradingrecord/normalization/internal/adapter/postgres/result.go) | `RESULT_READY` 선점, stage 저장·keyset 조회, 참조 무결성 확인 |
| [`adapter/compute`](../internal/modules/tradingrecord/normalization/internal/adapter/compute/result_reader.go) | descriptor·payload 요청과 strict streaming parser |
| [Run workspace spool](../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/result_spool.go) | 암호문 임시 파일. 삭제가 쓰는 Run lock을 공유 mode로 잡는다 |
| [`normalization.NewReceiver`](../internal/modules/tradingrecord/normalization/result.go) | tick 하나를 조립하는 공개 API |

stage의 형식(`STREAM_V2`, 정본 JSON 행, section hash, UTF-16 정렬 key)은 Core와 같다. 새 table이나 column은 없으며
Core V5~V7의 staging table과 `result_attempt_count`를 쓴다.

## 수신 판단

| 상황 | 저장 |
|---|---|
| scope가 닫힘(수신 전·후) | dispatch·Run `OBSOLETE`, stage 삭제 |
| descriptor의 job·attempt·generation·input hash·version set 불일치 | download 없이 `INPUT_SET_HASH_MISMATCH` |
| result pin, 전달 policy, encoding, 크기, 만료 불일치 | download 없이 각 code로 Session 실패 |
| 길이·transport hash 불일치 | 같은 payload를 한 번만 더 읽는다. 사용 여부는 `last_failure_code`에 남는다 |
| 연결 중단·5xx·spool 사용 불가·local 저장 실패 | backoff. 결과 수신 시도 예산이 끝나면 Session 실패 |
| 수신·검증·발행이 lease의 90% 안에 끝나지 않음 | 작업을 취소하고 같은 backoff·예산([후속](#후속-lease-안에-끝나지-않는-결과)) |
| parse·hash·count·identity·참조 검증 실패 | Session `PROCESSING_FAILED`, stage 삭제 |
| 검증 통과 | stage `VALIDATED`, dispatch는 `RESULT_READY`, lease 해제 |

- payload 전체의 transport hash가 일치한 뒤에만 parse하고 저장한다. spool에서 다시 읽은 bytes의 hash도 비교한다.
- 완전한 stage(base 문서가 있음)는 payload를 다시 받지 않고 재검증한다. payload가 만료된 뒤에도 가능하다. base가 없는
  stage는 같은 payload로 채우고, 다른 형식의 stage는 행까지 버리고 다시 받는다.
- 모든 batch Tx는 dispatch 행을 잠그고 만료 전 lease를 확인한다. lease를 잃으면 아무것도 쓰지 않고 끝낸다.
- 만료 전 `VALIDATED` stage가 있는 dispatch는 다시 선점하지 않는다.

## Core·설계 검토안과 다른 점

| 항목 | 이 구현 | 이유와 남은 것 |
|---|---|---|
| 결과 version | `TRADING_NORMALIZATION_RESULT_V1` Run만 선점 | V2 supplement는 이 순서 밖이다. 같은 DB에서 V2 Run은 지원하는 process가 처리해야 한다 |
| 재조회 허용 횟수의 영속 | 첫 transfer 불일치를 `last_failure_code`에 남기고 그 code를 가진 claim은 다시 읽지 않는다 | 새 column 없이 NWR-A16을 만족한다. Core는 한 claim 안의 2회만 제한한다 |
| 참조 검증 순서 | hash·count 재계산 전체 뒤에 참조 SQL 확인 | 여러 결함이 함께 있을 때 저장하는 code가 Core와 다를 수 있다 |
| 검증 뒤 상태 | 발행하지 않고 `VALIDATED` 보관 | 발행·ACK는 S5다. 그때까지 Session은 `VALIDATING`이다 |
| spool 암호 | 파일마다 새 key의 AES-256-CTR. 무결성은 평문 hash 재확인 | key는 process memory에만 있어 재시작 뒤 남은 파일은 읽을 수 없다. 삭제 Worker가 Run directory와 함께 지운다 |

## 증적

단위 test:
[정본 형식](../internal/modules/tradingrecord/normalization/internal/domain/result_canonical_test.go),
[Compute oracle vector의 parse·재검증과 변조 거절](../internal/modules/tradingrecord/normalization/internal/adapter/compute/result_reader_test.go),
[spool의 암호문 저장과 삭제 lock](../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/result_spool_test.go).

vector는 Compute의 synthetic `result-integrity-v1.json`을 그대로 복사한 것이다.

[PostgreSQL 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_result_test.go)
(test용 TLS Compute, vector를 제출한 job에 맞춰 다시 hash한 payload):

- 저장 행의 재검증과 `VALIDATED`, 미발행, 재선점 없음, spool 정리.
- 만료 뒤 완전 stage 재사용, 저장 행 변경 거절, 부분·다른 형식 stage의 재수신.
- download 전 descriptor 거절 7가지, transport hash가 맞는 변조 payload 거절.
- transfer 불일치의 한 번 재조회와 claim을 넘는 소진, 중단 transfer의 retry 예산.
- download 중 lease 상실과 Book 삭제 상태, V2 Run 미선점.

2026-12-18 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17) 결과:

- gofmt와 `go vet ./...`, import boundary test, 문서 링크 검사 통과. workspace는 `GOOS=linux go vet`도 통과했다.
- 전체 `go test -count=1`은 package 묶음 네 개로 나눠 병렬 실행했다. 10건이 실패했다: Main·listener 실행 test
  6건(listen 실패 또는 socket 오류, 알려진 Windows 현상), `bookdeletion`의 DB identity 확인 1건, 삭제 대기 race test
  1건, 그리고 `bookdeletion` 나머지 묶음의 8분 제한 초과다. 시간이 초과된 묶음은 둘로 다시 나눠 실행했고 그중
  `TestRawArtifactWorkerMainRecordsTheOriginalDeadlineFailure` 1건이 더 실패했다.
- 실패한 test는 각각 다시 실행해 모두 통과했다. 전체 실행 뒤 추가한 stage 재수신 test를 포함한 결과 통합 test도
  다시 실행해 통과했다.
- `-race`는 로컬에서 test binary가 시작하지 못해(`0xc0000139`) **미실행**이다. CI 결과로 확인한다.

## 후속: 결과 V2의 Domain 계산

[결과 V2 발행 설계](../docs/design/normalization-worker/result-v2-supplement.md#구현-순서)의 2단계다. 접수·선점·수신 reader는 V1
그대로라 운영 동작 경로는 열리지 않는다.

- `ResultPinV2`와 `ResultPin.Supported`를 두고, `NewAdmission`은 설정이 아닌 입력으로 받은 쌍을 기록한다. 접수 caller는 V1을
  넘긴다.
- `VerifyStaged`는 payload의 쌍을 root 필드보다 먼저 본다. 지원하지 않거나 교차한 쌍은 `RESULT_SCHEMA_UNSUPPORTED`, Run과
  다른 쌍은 `RESULT_VERSION_PIN_MISMATCH`다. V1 Run에 알 수 없는 쌍이 오면 전에는 mismatch였으나 이제 unsupported다.
- V2는 section 10개와 V2 hash 규격을 쓴다. manifest의 hash 규격은 V1 그대로다.
- 보충 입력은 빈 배열을 가진 singleton과 ReviewUnit별 행으로 읽고, 받은 값을 정규화하지 않는다. 한 행 안의 필드·근거·순서·
  금액 규칙을 manifest hash 다음, count와 digest 앞에서 검사한다.
- 행끼리 대조하는 검사는 `SupplementStage`가 맡는다. PostgreSQL stage는 아직 구현하지 않아 V2 검증은 결과 code 없는 오류로
  거절된다. V2 결과는 선점하지 않으므로 지금 도달하는 경로는 없다.

[보충 입력 단위 test](../internal/modules/tradingrecord/normalization/internal/domain/supplement_test.go)는 Context의 `result-integrity-v2.json`(변경 없이 복사)에서 section·manifest·result
hash가 같음을 확인한다. 정본 `invalidCases` 5개 중 행 안의 규칙 2개는 정해진 code로 거절한다. 나머지 3개는 참조 검사까지
도달하는 것만 확인했고 code는 3단계에서 확인한다. V1은 기존 Compute vector와 key test가 그대로 통과한다.

2026-12-20 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17, `TRADING_REVIEW_REQUIRE_DB=1`) 결과:

- gofmt(CR 제거 뒤), `go build ./cmd/...`, `go vet ./...` 통과. import boundary test 통과.
- `go test -count=1 -timeout=15m ./...`는 51개 package가 통과했고 `bookdeletion` 1개에서 5건이 실패했다(DB 접속 실패,
  DB identity 확인 실패, fixture 준비 실패, Worker 실행 대기 2건). 이 5건은 따로 실행해 모두 통과했다. 전체가 한 번에
  통과한 로컬 실행은 없으며 `-race`는 실행하지 않았다.
- 확인하지 않은 것: V2의 reader·staging·참조 검사·발행, PostgreSQL에서의 V2 검증, 실제 Compute.

## 후속: 결과 V2의 수신·staging과 행 대조

[결과 V2 발행 설계](../docs/design/normalization-worker/result-v2-supplement.md#구현-순서)의 3단계다. 접수와 두 선점은 V1
그대로이며 발행은 아직 보충 입력을 저장하지 않는다. 결과 선점에 V2를 넣기 전에 4단계가 먼저여야 한다.

- reader는 Run의 결과 쌍을 받는다. V2 Run이면 보충 singleton과 ReviewUnit별 행을 하나씩 staging하고, `reviewUnitId`의 UTF-16
  순서를 읽는 동안 검사한다. 다른 쌍의 Run이면 보충 입력을 저장하지 않고 읽어 넘기며 있었다는 사실만 base에 남긴다.
- staging은 payload의 쌍을 지원 여부, Run의 쌍 순서로 본다. 보충 행은 descriptor의 `reviewUnitCount`를 넘으면
  `EVIDENCE_REFERENCE_INVALID`다.
- PostgreSQL stage의 대조 검사는 Core·Compute의 규칙을 따른다. 설계의 결정대로 오류 code는 Context 정본을 따르고, 손익
  통화는 Run에 고정한 instrument의 `settlementAsset`과도 비교한다. 뒤의 비교는 Core·Compute에 없어 Go만 더 엄격하다.
- Summary record의 설명은 Core·Compute처럼 `summaryRecordId`가 그 record이고 그 unit을 가리키는 match 또는 issue를 요구한다.

[reader 단위 test](../internal/modules/tradingrecord/normalization/internal/adapter/compute/result_reader_test.go)와
[PostgreSQL 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_result_v2_test.go)로 확인했다. 통합 test는 실제
Receiver와 adapter를 조립하되 **선점 결과의 쌍만 V2로 바꾸고**, 선점 뒤 Run의 instrument 조건을 vector의 instrument로
바꾼다. 전환 잠금으로 발행은 막는다.

- Context vector는 `VALIDATED`가 된다. 정본 `invalidCases` 5개는 hash를 다시 계산하지 않아도 정해진 code로 실패한다.
- 행 형식·순서·중복·상한, unit·record·allocation·통화·Summary 참조를 하나씩 어긴 결과와 여러 unit에 걸친
  `allocationId` 중복의 실패 code.
- V1 Run에 V2 payload, V2 Run에 V1 payload, 보충 입력이 붙은 V1 payload.
- 확인하지 않은 것: 실제 Compute의 V2 결과, Core migration을 적용한 schema, 최대 크기.

2026-12-20 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17, `TRADING_REVIEW_REQUIRE_DB=1`) 결과:

- gofmt(CR 제거 뒤), `go build ./cmd/...`, `go vet ./...` 통과. import boundary test 통과.
- `go test -count=1 -timeout=15m ./...`는 49개 package가 통과하고 3개에서 5건이 실패했다: `dbretry`의 DB 접속
  socket 오류 1건, `bookdeletion`의 DB identity 확인·Worker 진행 대기 2건, `importcreate`의 fixture 준비·dispatch
  동시 실행 2건. `dbretry`와 `bookdeletion`의 실패 test는 다시 실행해 통과했다.
- `importcreate`는 `allocationId` 중복 case를 더한 뒤 package 전체를 다시 실행해 Main listener 기동 1건만 실패했고,
  그 test는 따로 실행해 통과했다.
- 전체가 한 번에 통과한 로컬 실행은 없으며 `-race`는 실행하지 않았다.

(후속 2026-12-28: 할당에 속하지 않는 근거가 Position 요약 하나뿐인지도 [검사한다](ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md#발행-전-검사).)

## 확인하지 않은 것

- 실제 Compute와의 요청·응답. 요청 형식과 응답 field는 Compute·Core source를 읽어 대조했다.
- Linux의 spool 공유 lock 실행. 로컬에서는 `GOOS=linux go vet`까지만 했고 실행은 CI에 맡긴다.
- NWR-A17의 최대 크기 payload, heap·disk 측정, 동시 수신. parser의 depth·item 크기 제한과 batch 상한만 있고
  disk quota는 없다.
- NWR-A19의 batch 사이 lease 상실. download 중 상실만 확인했다.
- lease는 갱신하지 않는다. 한 Run의 수신·저장·검증·발행이 lease의 90%보다 길면 실패한 시도로 기록한다
  ([후속](#후속-lease-안에-끝나지-않는-결과)). 운영 lease 값은 결과 크기를 측정해 정한다.
- Core scheduler와 같은 DB에서의 동작. Core 정규화 scheduler를 끄기 전에는 켜지 않는다(S6 조건).
- 발행·ACK(S5), 삭제로 폐기한 결과의 ACK(S5), Main 모드·drain(S6).

## 후속: lease 안에 끝나지 않는 결과

전에는 result tick이 lease를 넘겨 취소되면 아무것도 기록되지 않았다. 재시도 한도는 실패를 기록할 때만 확인하므로 같은
dispatch가 다시 선점돼 반복됐고, `next_attempt_at`이 그대로여서 뒤의 결과도 선점되지 않았다. 고치기 전 code에서 두
동작을 아래 통합 test로 재현했다.

### 처리 방식의 근거

- Context `docs/TRADING_VERSIONING.md`는 local quota·처리 timeout 부족을 payload 초과로 분류하지 않고
  `TEMPORARY_DEPENDENCY_FAILURE`의 Run 고정 RetryPolicy 예산으로 다룬다. 새 오류 code·상태·column은 만들지 않았다.
- 같은 문서의 ADR-067 문단은 결과 수신의 terminal 실패를 `retryable=false`, `userAction=WAIT_FOR_RECOVERY`로 정한다.
  기존 수신 실패와 같다. 같은 문서의 code 표는 `TEMPORARY_DEPENDENCY_FAILURE`의 예산 소진을 `RETRY`로 적어 두 문장이
  다르며, 이 변경은 수신 경로의 기존 값을 바꾸지 않았다.

### 동작

- 수신 tick의 작업은 lease의 90%에서 취소한다. 남은 10%는 그 claim을 가진 채 결과를 기록하는 시간이다. 기본 15분이면
  작업에 쓰는 시간은 13분 30초다.
- 취소되면 기존 `retry`를 쓴다. 예산이 남으면 `last_failure_code`를 남기고 lease를 풀며 `next_attempt_at`을 뒤로
  미뤄 그동안 다른 결과가 선점된다. 예산(시도 횟수 또는 접수부터의 시간)이 끝났으면 Run·Session을 실패로 끝내고 stage를
  지운다.
- 완전한 stage는 남으므로 다음 시도는 다시 받지 않고 검증부터 한다.
- tick은 `context.DeadlineExceeded`를 돌려주고 Worker는 전처럼 `tick_deadline`을 남긴다.
- drain처럼 호출자가 취소한 tick은 결과의 실패가 아니므로 전처럼 아무것도 기록하지 않는다.

기본 RetryPolicy(5회, 30분)에서는 작업 하나가 13분 30초를 쓰면 시도 횟수보다 시간 예산이 먼저 끝난다. 접수부터 30분이
이미 지난 Run은 한 번 시간 초과하면 바로 실패한다. 기존 일시 실패와 같은 규칙이다.

### 증적

[PostgreSQL 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_result_lease_test.go)는 lease를
9초로 줄이고 `pg_sleep` trigger로 문장 하나를 lease보다 길게 만든다.

- staging이 끝나지 않는 결과: 첫 시도 뒤 기록·lease 해제, 두 번째(`maxAttempts` 2)에서 Run·Session 실패와 stage 삭제.
- 발행이 끝나지 않는 결과가 앞에 있을 때 뒤의 결과가 발행된다.
- 호출자가 취소한 tick은 아무것도 기록하지 않는다.

2026-12-21 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17, `TRADING_REVIEW_REQUIRE_DB=1`) 결과:

- gofmt(CR 제거 뒤), `go build ./cmd/...`, `go vet ./...`, `tradingrecord`의 `GOOS=linux go vet`, import boundary test,
  문서 링크 검사 통과.
- `go test -count=1 -timeout=15m ./...`는 51개 package가 통과했고 `bookdeletion`이 15분 제한을 넘었다. 이 package만
  40분 제한으로 다시 실행해 삭제 Worker Main test 3건이 실패했다. 세 건 모두 Worker의 listener 기동
  실패(`os_error_code` 10014)였고 그 3건만 다시 실행해 통과했다.
- 전체가 한 번에 통과한 로컬 실행은 없으며 `-race`는 실행하지 않았다.

### 남은 범위

- 기록 transaction이 실패하거나 남은 10%를 넘기면, 그리고 process가 죽으면 전처럼 lease 만료 뒤 다시 선점한다. 이
  claim은 `result_attempt_count`에 세지만 한도는 다음에 실패를 기록할 때만 확인한다. 반복해 process가 죽는 결과는
  여기서 막지 않는다.
- 큰 결과의 검증 자체를 빠르게 하는 일(참조 검사 SQL)과 lease 값 조정은 이 변경에 없다. 실제 크기의 입력으로는
  실행하지 않았다.
- 문장이 취소되면 pgx가 connection을 닫으므로, transaction 안에서 시간이 다하면 Runner의 rollback cleanup 관찰이 함께
  남는다.
