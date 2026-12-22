# Go Normalization Worker 인수 설계

상태: **설계 후보**(2026-12-18). 코드·migration·설정은 바꾸지 않았다. 대조 기준은 Go `9f64087`, Core
`eb892bd`, Compute `a1c3e52`, Context `48ad6da`다.

[Worker 실행 명세 검토안](README.md)(W01~W10, NWR-A01~A28)은 그대로 쓴다. 이 문서는 그 뒤에 달라진 사실,
Go에 아직 없는 능력, 구현 순서, 전환 조건을 더한다. 검토안의 source 기준(Core `d49a1d8`)은 오래됐으므로
각 구현 단위를 시작할 때 해당 source를 다시 대조한다.

## 결정과 전제

- 2026-12-18 사용자 결정: Go가 접수한 Run은 Go Worker가 처리하고, Go 업로드·validate 중계는 그 Worker 뒤에 켠다.
  저장소·키 공유는 택하지 않는다. Context에는 [PR #113](https://github.com/refinvest-dev/context/pull/113)의
  초안에 기록 중이며 병합·ADR 채택 전이다.
- [ADR-099 접수 설계](../import-validate-admission.md)의 Run·Attempt·Dispatch 저장 형식을 입력으로 쓴다.
  [서비스 E2E](https://github.com/refinvest-dev/integration/pull/92)에서 Core scheduler가 저장소·키를 공유한
  조건에서 Go가 접수한 Run을 `ACCEPTED`까지 처리했다. row·JSON 형식이 Core 실행으로 한 번 확인된 것이며
  Go Worker의 검증은 아니다.
- 삭제 인계 정책(ADR-097)의 단일 writer를 정규화에도 적용한다.

## Source에서 확인한 사실

| 항목 | 사실 | 설계에 미치는 영향 |
|---|---|---|
| dispatch claim | `status`·`next_attempt_at`·lease를 `FOR UPDATE SKIP LOCKED`로 고른다. `PENDING`은 `create_started_at IS NULL`만 대상이고 claim이 이 값을 쓴다. Run의 접수 주체를 구분하는 column은 없다 | 같은 DB에서 Core scheduler와 Go Worker가 함께 돌면 서로의 Run을 가져간다 |
| Core scheduler 설정 | `refinvest.compute.enabled` 하나가 Backtest `ComputeDispatchScheduler`와 `TradingNormalizationDispatchScheduler`를 함께 켠다 | 이 설정을 끄면 Backtest도 멈춘다. 이후 [core-api#206](https://github.com/refinvest-dev/core-api/pull/206)이 정규화만 끄는 `refinvest.trading-review.normalization.scheduler-enabled`를 추가했다 |
| Core 실행 주기 | dispatch·poll·결과 수신·ACK는 5초, staging 정리는 1분 주기이고 한 번에 최대 20건이다 | Go 값으로 그대로 채택하지 않는다 |
| 읽기 grant | 32 byte 난수와 HMAC으로 만든 token의 hash만 `trading_artifact_read_grants`에 저장한다. 만료 5분, 1회 소비다. URL은 `{grant base}/internal/trading-review/artifact-grants/{token}`이다 | Go가 자기 발급기와 redemption 경로를 가져야 한다 |
| Compute의 원본 다운로드 | `accessUri`의 host가 `trading_review_artifact_hosts` 목록에 있어야 한다. 목록은 여러 값을 받는다. redirect는 거절하고 media type은 CSV 계열 둘이다 | Go API host를 Compute 설정에 추가해야 한다 |
| Compute endpoint | `POST /trading-review/normalization-jobs`(`Idempotency-Key`는 `compute_key`), job 조회, `grant-updates`, `result`, `terminal-payloads/{payloadId}`, `jobs/{jobId}/acknowledgement` | 삭제용 client와 별개의 정규화 client가 필요하다 |
| 발행 대상 | Core `V5`의 Ledger Revision·근거 snapshot·record·review unit·allocation, Book 최신 pointer, Session 생성 Revision, ACK outbox, staging table. 발행 row는 UPDATE를 막는 trigger가 있다 | 발행 단계는 접수보다 훨씬 크다 |
| 전환 gate | `trading_normalization_transition`의 PAUSE는 접수와 **새 발행**을 함께 보류하고 poll·grant 복구·ACK 재시도는 유지한다([Core 전환 절차](https://github.com/refinvest-dev/core-api/blob/eb892bd43ef35ff67949b0ef7cd5f5651f8a2610/operations/NORMALIZATION_CUTOVER.md)) | PAUSE 상태에서는 성공한 Run이 끝까지 가지 않으므로 drain 수단으로 그대로 쓸 수 없다 |

## Go의 현재 상태와 간극

| 능력 | 현재 | 필요 |
|---|---|---|
| Run·Dispatch 저장 | 접수 Insert만 있다 | claim·lease·CAS·counter |
| 원본 읽기 | `adapter/outbound/storage/rawlocal`은 쓰기와 upload recovery만 있다. 복호화 읽기 API가 없다 | 크기·동시성이 제한된 복호화 읽기 |
| 읽기 grant | 없다 | 발급 저장과 redemption HTTP |
| Compute | 삭제 client(`deletion/internal/adapter/compute`)만 있다 | 정규화 client |
| Worker 수명 | 삭제 Worker loop(`internal/bootstrap/deletion_loop.go`)가 있다 | 정규화용 Main 모드 |
| 결과 수신·검증 | 없다 | 보호된 spool, strict streaming parser, 독립 검증 |
| Ledger 발행·ACK | 없다(삭제의 inventory 읽기만 있다) | 원자 발행과 ACK outbox |
| Schema | Go migration에 정규화·Ledger table DDL이 없다. 공용 DB의 Core `V3`~`V10`이 정본이다 | 같은 column·제약·trigger를 가진 test fixture |

## 배치

`internal/modules/tradingrecord` 기준이다. 업무 판단은 TradingRecord application이 소유한다.

| 위치 | 책임 |
|---|---|
| `internal/application/normalization` | W01~W08의 처리 순서와 Tx 경계 |
| `internal/domain/normalization` | 기존 identity·hash에 상태 전이·재시도 계산을 더한다 |
| `internal/port/outbound/persistence` | dispatch·grant·staging·발행·ACK를 실제 consumer별 Store로 나눈다([23번](../../architecture/23-reader-store-contracts.md)) |
| `internal/adapter/outbound/postgres/normalization` | 조건부 Update와 발행 SQL |
| `internal/adapter/outbound/compute/normalization` | Compute 정규화 client |
| `internal/adapter/inbound/http/artifactgrant` | grant redemption. **API process에 둔다**(권장) |
| `internal/composition`, `internal/bootstrap` | 조립과 기본 off인 Worker 모드 |

redemption을 API process에 두는 이유는 TLS listener·제한 drain·원본 저장 key를 API가 이미 갖기 때문이다.
Worker는 health listener만 있으므로 원본을 내보내는 경로를 새로 열지 않는다. grant의 HMAC secret은 별도 설정으로
두고 Core 내부 API key를 재사용하지 않는 것을 권장한다. 설정 key 이름은 정하지 않았다.

Run·Dispatch·attempt token은 UUID를 유지한다. Ledger 계열 식별자는 Core schema 형식을 따르며 S5에서 대조해 정한다.

## 전환 조건

Go Worker를 Core가 함께 쓰는 DB에서 켜려면 다음이 먼저다.

1. Core의 정규화 scheduler 끄기. [core-api#206](https://github.com/refinvest-dev/core-api/pull/206)의 `refinvest.trading-review.normalization.scheduler-enabled=false`
   (`REFINVEST_TRADING_NORMALIZATION_SCHEDULER_ENABLED`, 기본 `true`, 재기동해야 적용)를 같은 DB를 쓰는 **모든** Core
   instance에 적용하고 이전 process의 종료를 확인한다. 한 대라도 남으면 서로의 Run을 가져간다. Go는 Core의 설정을 확인할 수
   없으므로 운영 검사 항목이다. 이 설정은 접수를 막지 않고 PAUSE·drain 수단이 아니다
   ([Core 전환 절차](https://github.com/refinvest-dev/core-api/blob/449db38846d070db99b8bb6a8a78a8f9dbd5d2d3/operations/NORMALIZATION_CUTOVER.md#core-scheduler-switch)).
2. 전환 전에 Core가 접수한 진행 중 Run의 처리 방법. drain(새 접수만 막고 완료를 기다림)을 권장하되, 위 PAUSE
   의미 때문에 접수만 막는 수단을 따로 정해야 한다. Go가 넘겨받는 방식은 Core의 원본·grant를 읽어야 한다.
3. Core 저장소에 올라간 원본을 가진 `RECEIVED` Session의 처리. 키 인계와 TTL 만료 후 시작 중 선택이
   [PR #113](https://github.com/refinvest-dev/context/pull/113)에 미결정으로 남아 있다.
4. Go는 **만료 전인데 원본 객체가 없는 경우를 만료로 확정하지 않는다.** 재시도 가능한 운영 실패로 두고
   기한이 지나면 운영 확인 대상으로 남긴다. Core의 현재 동작(`SOURCE_ARTIFACT_EXPIRED`)을 옮기지 않는다.

## 구현 순서

각 단계는 별도 PR이고 기본 off다. S6 전에는 Worker 모드를 열지 않는다. 수용 ID는 [검토안](review-and-acceptance.md)의 것이다.

| 단계 | 내용 | 주 수용 |
|---|---|---|
| S0 | 전환 선행: Core 정규화 scheduler 분리 설정(core-api#206으로 추가)과 전환 조건의 결정. S1~S5의 격리 구현은 막지 않고 S6 전에 필요하다 | — |
| S1 | 원본 복호화 읽기, grant 발급 저장, redemption HTTP | NWR-A03·A04 |
| S2 | dispatch claim, Compute 제출, UNKNOWN 보류·복구 | NWR-A01·A02·A05·A06 |
| S3 | 상태 poll, grant 갱신, 재시도·terminal | NWR-A08~A14 |
| S4 | 결과 수신·spool·staging·독립 검증 | NWR-A15~A20 |
| S5 | Ledger 원자 발행과 ACK | NWR-A21~A24 |
| S6 | 정리·삭제 연계·종료, Main Worker 모드, 서비스 E2E | NWR-A25~A28 |

사용자 명시 Retry, 결과 V2 supplement([별도 설계](result-v2-supplement.md)), 재처리 R2/A2는 이 순서 밖이다.

## S1 상세: 읽기 grant

S2가 Compute에 보낼 grant를 만들고 Compute가 원본을 한 번 가져가게 한다.

### IssueReadGrant(내부)

| 항목 | 내용 |
|---|---|
| Command | dispatch ID, Session ID, attempt token, deletion generation, Run에 고정한 artifact descriptor(ID·role·SHA-256·길이·media type) |
| Result | `accessUri`, 만료 시각, descriptor |
| 순서 | eligibility 조회 → Tx 밖에서 객체 존재 확인과 token 생성 → 같은 조건을 가진 단일 `INSERT ... SELECT` |
| Eligibility | Account·Book `ACTIVE`, Session `VALIDATING`이며 `deletion_pending` 아님, active Run·dispatch·attempt token·deletion generation 일치, artifact `ACTIVE`이며 만료 전, descriptor와 저장 값 일치 |
| 실패 | descriptor 불일치는 identity conflict, 만료는 만료, 조건 상실은 발급 없음, 만료 전 객체 부재는 재시도 가능한 운영 실패 |

### RedeemReadGrant(HTTP)

| 항목 | 내용 |
|---|---|
| 경로 | `GET /internal/trading-review/artifact-grants/{token}`(Core와 같은 형식) |
| 순서 | token HMAC 확인 → 현재 조건을 모두 다시 검사하며 `consumed_at`을 쓰는 단일 `UPDATE ... RETURNING` → commit → 복호화 stream |
| 실패 | 위조·만료·소비됨·조건 상실은 구분 없이 404. 소비 뒤 stream이 실패해도 grant를 되살리지 않는다 |
| 보호 | `no-store`, redirect 없음. token·URL·객체 경로를 log·trace·metric에 남기지 않는다 |
| 한도 | 원본 최대 크기와 동시 다운로드 수를 제한하고, 제한 drain에 stream을 포함한다 |

### S1 수용

- 발급과 redemption 사이에 Raw-only·Session·Book 삭제가 commit되면 404이고 원본이 나가지 않는다.
- 같은 token의 동시 요청 중 하나만 성공한다.
- 다른 attempt token·deletion generation·role·hash의 grant는 거절한다.
- 만료 경계(`expires_at`, `raw_expires_at`)와 객체 부재를 구분한다.
- Go가 업로드한 암호문을 Go가 복호화한 바이트의 길이·SHA-256이 저장 값과 같다.

## 열린 질문

| 질문 | 소유 | 막는 단계 |
|---|---|---|
| 진행 중 Core Run의 drain·인계, 접수만 막는 수단 | Context·Core·운영 | 전환(S6) |
| Core 원본·키 인계 여부, Go의 원본·Session 만료 처리, 운영 키 보관·교체 | Context(PR #113) | 전환, 만료는 S6 |
| Validate의 grant 갱신 기한 해석, RetryPolicy 운영 값 | Context | S3 |
| Compute의 artifact host 목록에 Go API 추가, TLS 신뢰 | 운영·Compute | 전환(E2E는 fixture CA로 확인) |
| grant HMAC secret·base URL 설정 key | Go, 필요 시 Context | S1 활성화 |

S1·S2의 격리 구현은 위 질문 없이 시작할 수 있다. 시작하려면 구현 범위를 따로 정한다.
