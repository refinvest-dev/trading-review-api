# Normalization dispatch 제출 격리 구현 검증

[Go Normalization Worker 인수 설계](https://github.com/refinvest-dev/trading-review-api/pull/239)의 S2다.
접수된 `PENDING` dispatch를 선점해 Compute에 job 생성을 보내고, 결과를 모르는 생성은 보류한 뒤 같은 identity로
다시 보내 복구한다. **Worker Main 모드와 설정 key는 없으며 실제 Compute를 호출한 적이 없다.**

대조 기준: Context `0054ec2`, Core `fca3440`, Compute `a1c3e52`.

## 구현

| 위치 | 내용 |
|---|---|
| [`application/normalization`](../internal/modules/tradingrecord/internal/application/normalization/dispatch.go) | 선점 → Tx 밖 입력 검증·grant 발급·제출 → 결과 기록 Tx |
| [`domain/normalization`](../internal/modules/tradingrecord/internal/domain/normalization/submission.go) | 저장된 입력의 `inputSetHash`·artifact·instrument terms 검증과 [재시도 계산](../internal/modules/tradingrecord/internal/domain/normalization/retry.go) |
| [`postgres/normalization`](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization/dispatch.go) | 전환 잠금, `FOR UPDATE SKIP LOCKED` 선점, lease 조건부 결과 저장 |
| [`compute/normalization`](../internal/modules/tradingrecord/internal/adapter/outbound/compute/normalization/client.go) | `POST /trading-review/normalization-jobs`와 응답 분류 |
| [`NewNormalizationDispatcher`](../internal/modules/tradingrecord/normalization_dispatch.go) | tick 하나를 조립하는 공개 API. grant 발급은 [S1](NORMALIZATION_READ_GRANT_VERIFICATION.md) 능력을 받는다 |

## 선점과 전환 잠금

- tick 하나는 dispatch 하나를 처리한다. 전용 connection에서 `trading_normalization_transition`의 shared session lock을
  선점부터 결과 저장까지 유지하고 `paused`면 선점하지 않는다. PAUSE의 exclusive lock은 진행 중 생성의 기록 뒤에 commit한다.
- 잠금 connection 외에 하나가 더 필요하므로 instance당 동시 전송은 1개다. 제한 전에는 동시 tick이 pool 4개를 모두
  잡고 서로를 기다리는 것을 통합 test에서 확인했다. pool 최대가 2 미만이면 조립을 거절한다.
- 선점은 lease와 `create_started_at`을 한 문장으로 commit한다. 부모 잠금은 잡지 않으며 전송 중에도 잡지 않는다.

## 생성 결과와 UNKNOWN 복구

생성 요청은 Run에 고정한 값과 새 grant로 만든다. Compute fingerprint는 `accessUri`·`expiresAt`을 제외하고, Context
계약(ADR-064)은 같은 key·fingerprint의 재전송에 최초 `202/jobId`를 돌려준다. 따라서 재현용 별도 저장 없이 원 요청을
다시 만든다.

| 결과 | 저장 |
|---|---|
| 일치하는 `202` | dispatch·Run `SUBMITTED`, job ID, attempt binding, audit |
| 용량 초과 `503`(정해진 code와 양의 `Retry-After`) | 저장 없음이 확인된 것이므로 `RETRY_WAIT`. 예산 소진 시 Session 실패 |
| 응답 유실·해석 불가 `202`·429·그 외 5xx | `CREATE_OUTCOME_UNKNOWN`. 생성 표시를 유지하고 backoff 뒤 재전송 |
| `422 ARTIFACT_REFERENCE_EXPIRED` | Compute가 저장 전에 grant를 만료로 본 것이므로 용량 초과처럼 `RETRY_WAIT` |
| 보내기 전 일시 실패 | 처음 생성이면 `RETRY_WAIT`, 복구 중이면 UNKNOWN 유지 |
| 처음 생성의 거절(400/401/403/409/422, 응답 identity·pin 불일치) | Run·dispatch `TERMINAL_FAILURE`, Session `PROCESSING_FAILED` |
| 복구 중의 거절 | 원 요청의 접수 여부를 확정하지 않으므로 UNKNOWN 유지 |

- **UNKNOWN은 실패로 확정하지 않는다.** Run의 retry policy 예산이 끝나면 `CREATE_OUTCOME_HELD`로 남겨 자동 선점에서
  제외한다.
- 원본 만료는 `SOURCE_ARTIFACT_EXPIRED`로 실패시키지만, 만료 전 객체 부재는 `SOURCE_ARTIFACT_MISSING`으로 재시도하고
  예산이 끝나면 `SOURCE_ARTIFACT_MISSING_HELD`로 남긴다. Core의 만료 처리를 옮기지 않았다.
- 두 보류 상태는 `PENDING`과 `create_started_at`을 유지한다. Core V10의 운영자 함수
  `trading_normalization_reconcile_create`(PAUSE 뒤 실행)의 대상 조건과 같고, 전환의 `VERIFY`·`RESUME`은 이 상태가
  남아 있으면 거절한다. **Go가 저장한 상태에 그 함수를 실행해 보지는 않았다.**
- 결과 저장은 Account → Book → Session → Run을 확인한 뒤 만료 전 lease를 가진 claim만 바꾼다. scope가 닫혔으면
  binding 없이 `OBSOLETE`로 둔다. 생긴 job의 삭제는 삭제 흐름이 Run ID로 처리한다.

## 증적

단위 test:
[재시도 계산](../internal/modules/tradingrecord/internal/domain/normalization/retry_test.go),
[Compute client](../internal/modules/tradingrecord/internal/adapter/outbound/compute/normalization/client_test.go),
[결과별 저장 규칙](../internal/modules/tradingrecord/internal/application/normalization/dispatch_test.go).

[PostgreSQL 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_dispatch_test.go)
(test용 TLS Compute):

- 접수한 Run을 제출하고, 요청의 두 grant가 업로드한 byte를 한 번씩 전달한다.
- 응답 유실 뒤 재전송은 같은 key이며 grant URI·만료를 뺀 body가 같다. 예산 소진 뒤에는 보류한다.
- 전송 중 중단한 claim은 lease 뒤에 복구한다. 두 instance의 동시 tick은 생성을 한 번 보낸다.
- lease를 잃은 claim은 아무것도 저장하지 않고, 전송 중 scope가 닫히면 job을 binding하지 않는다.
- 전송 중 실제 Raw-only 삭제 접수가 기다리지 않고 commit한다.
- 용량 초과·인증 거절·원본 만료·객체 부재의 저장 상태, PAUSE 중 미선점과 PAUSE의 대기.

2026-12-18 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17) 결과:

- gofmt와 `go vet ./...` 통과. 전체 `go test -count=1`은 package 묶음으로 나눠 병렬 실행했다.
- 전체 실행에서 4건이 실패했다: Main·HTTP listener test 3건(`invalid pointer address`, 알려진 Windows 현상)과
  `bookdeletion` 1건(DB identity 확인 실패). 각 test를 다시 실행해 통과했다.
- dispatch 통합 test를 3회 반복했을 때 1건이 fixture 준비에서 실패했다(서버 SQL 오류 없음). 해당 test를 5회 다시
  실행해 통과했다.
- `-race`는 로컬에서 test binary가 시작하지 못해(`0xc0000139`) **미실행**이다. CI 결과로 확인한다.

## 후속: 지원하지 않는 결과 쌍의 선점 제외

[결과 V2 발행 설계](../docs/design/normalization-worker/result-v2-supplement.md#구현-순서)의 1단계다. 제출 선점 두 종류(미전송, 결과를
모르는 생성)는 dispatch의 결과 schema·hash 규격이 이 Worker의 지원 목록(현재 V1)에 있을 때만 잡는다. 그 밖의 dispatch는
`PENDING`으로 남고 lease, `attempt_count`, `create_started_at`, 실패 code를 바꾸지 않는다. Application의
`RESULT_SCHEMA_UNSUPPORTED` 판정은 방어 검사로 남겼다. poll은 저장된 쌍으로 조회하고 결과 선점은 이미 V1만 잡으므로
바꾸지 않았다(source 확인).

`TestDispatchLeavesAResultPairItCannotSubmit`은 변경 전 코드에서 V2 dispatch를 선점해 실패했고 변경 뒤 통과했다.
V2 행은 격리 test schema에서 Run과 Dispatch의 쌍 column을 직접 바꿔 만들었다. Core V9는 쌍 변경을 trigger로 막으며 그
trigger는 이 schema에 없다.

2026-12-20 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17, `TRADING_REVIEW_REQUIRE_DB=1`) 결과:

- gofmt(CR 제거 뒤), `go build ./cmd/...`, `go vet ./...` 통과.
- `go test -count=1 -timeout=5m ./...`는 48개 package가 통과하고 4개가 실패했다. `bootstrap`·`httpserver`는 Windows
  listener 오류, `importcreate`는 Main 기동 1건, `bookdeletion`은 fixture 준비·Account Worker 실패와 5분 제한 초과다.
- `bootstrap`·`httpserver`는 다시 실행해 통과했다. `bookdeletion`은 두 묶음으로 나눠(`-timeout=10m`) 한 묶음이 통과했고,
  실패했던 test 5건은 따로 실행해 모두 통과했다. `importcreate`는 단독 실행에서 1건(DB identity 확인)이 실패했고 그 test를
  다시 실행해 통과했다.
- dispatch 통합 test, Application 단위 test, import 경계 test는 마지막에 다시 실행해 통과했다.
- 전체가 한 번에 통과한 로컬 실행은 없다. `-race`는 실행하지 않았다.

확인하지 않은 것: V2 접수·검증·발행(2~7단계 전), 실제 Compute, Core migration을 적용한 schema에서의 선점.

## 후속: Worker의 V2 지원

[결과 V2 발행 설계](../docs/design/normalization-worker/result-v2-supplement.md#구현-순서)의 5단계다. 제출 선점 두 종류와 결과 선점이
같은 지원 목록(V1·V2)을 쓰고, Application의 제출 검사는 Domain의 지원 쌍을 따른다. 결과 선점은 이제 schema만이 아니라 Run의
schema·hash 규격 쌍을 비교한다. 접수는 V1 그대로라 새 V2 Run은 생기지 않는다.

- 3·4단계 test가 선점 결과의 쌍만 바꾸던 우회를 없앴다. 첫 제출 전에 저장된 Run·Dispatch의 쌍, `logicalKey`, Compute key,
  고정 종목을 V2 것으로 바꾸고 실제 module API의 dispatcher·poller·receiver·acknowledger로 진행한다.
- [V2 Worker test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_worker_v2_test.go): 제출부터 ACK
  `ACKNOWLEDGED`까지, 결과를 모르는 생성의 같은 key 재전송, 실패한 job의 새 Dispatch가 모두 V2 쌍이다.
- 지원하지 않는 쌍을 남겨 두는 test는 V3 값으로 바꿨다.
- 확인하지 않은 것: 실제 접수가 만든 V2 Run(6단계), 실제 Compute(7단계), Core V9의 trigger를 적용한 schema,
  V1만 지원하는 Worker와 V2 Worker의 동시 실행(NV2-A15).

2026-12-20 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17, `TRADING_REVIEW_REQUIRE_DB=1`) 결과:

- gofmt(CR 제거 뒤), `go build ./cmd/...`, `go vet ./...`, 문서 링크 검사 통과. import boundary test 통과.
- `importcreate`(두 묶음)와 `bookdeletion`(세 묶음)은 나눠서, 나머지 50개 package는 한 묶음으로 동시에 실행했다.
  `importcreate`와 나머지 package는 모두 통과했다.
- `bookdeletion`은 2건이 실패했다(DB 접속 socket 오류 1건, fixture 준비 1건). 두 test는 단독으로 3번씩 반복해 모두
  통과했다.
- `-race`는 실행하지 않았다. CI 결과로 확인한다.

**배포 순서**: 이 변경이 들어간 Worker를 모두 올린 뒤에만 접수를 V2로 바꾼다. 정규화 Worker 역할의 보충 table 권한도 그 전에
확인한다([발행 검증](NORMALIZATION_PUBLICATION_VERIFICATION.md#후속-결과-v2의-보충-입력-저장)).

## 확인하지 않은 것

- 실제 Compute와의 요청·응답. 요청 field와 fingerprint 규칙은 Compute source를 읽어 대조했다.
- Core scheduler와 같은 DB에서의 동작. 이 선점은 접수 주체를 구분하지 않으며 Core가 보류한 UNKNOWN도 가져간다.
  Core 정규화 scheduler를 끄기 전에는 켜지 않는다(S6 조건).
- Book·Account 삭제 접수와의 실제 교차. scope 상실은 column 직접 변경으로, Raw-only 삭제만 실제 접수로 확인했다.
- poll·grant 갱신·job 재시도(S3), 결과 수신(S4), 발행·ACK(S5), Main 모드·drain(S6).
