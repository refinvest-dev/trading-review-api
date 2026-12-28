# Analysis Worker 실행 명세

상태: **구현 전 설계 후보**. 현재 Go Worker는 standby이며 이 문서의 업무 tick/Port·HTTP/SQL·설정값을 구현하지 않는다.
[Domain](../analysis-domain/README.md) → [Use Case](../analysis-usecases/README.md) →
[HTTP 초안](../analysis-http-contract-draft.md) → [저장/Tx](../analysis-storage/README.md) 이후 실행 단계다.
AP01~06·ADR-071/073~078 DRAFT의 채택이나 업무 구현 전환을 의미하지 않는다.

## 문서 지도와 기준

| 문서 | 실행 단계 |
|---|---|
| 이 문서 | 전체 AW01~11·identity/counter/clock·Go 소비자 경계 |
| [준비·제출](preparation-and-submission.md) | AW01~03 claim·두 입력·create/UNKNOWN |
| [D8 입력 artifact 저장·grant·정리](input-artifact-storage.md) | AW02·AW03·AW10의 입력 파일 저장·단일 사용 grant·삭제 정합 결정 |
| [D9 준비 기한·lease·재시도 예산](preparation-deadline-and-leases.md) | AW01~03의 기한·claim·예산·UNKNOWN·실패 mapping과 구현 후속 단위 |
| [poll·grant·재시도](polling-grants-and-retries.md) | AW04~06 status·update receipt·Compute attempt/terminal |
| [D13 poll·grant 갱신·재시도](poll-grant-and-retry.md) | AW04~06의 poll claim·mode 선택·갱신 UNKNOWN·파일 유실·terminal 반영 결정 |
| [결과·발행](results-and-publication.md) | AW07~08 descriptor/단일 payload·sealed stage·일반/복합 공개 |
| [D14 결과 수신·보존·발행·ACK](result-publication-and-ack.md) | AW07~09의 저장 배치·검증·발행 Tx·최신 포인터·ACK·결과 삭제 결정 |
| [D10 결과 조회](result-reads.md) | ADR-106의 네 조회와 완료 Run의 상태·목록 표현 |
| [C11 거래의 근거 조회](review-unit-evidence.md) | 미뤄 둔 `getReviewUnitEvidence`의 선택지·응답 크기·계약 영향. ADR-108이 채택했다 |
| [C12 `sourceRowHash`의 정의](source-row-hash.md) | 원본 행 hash의 계약과 실제 값이 다른 문제의 선택지·저장된 행 처리. ADR-109가 채택했다 |
| [ACK·정리·종료](ack-cleanup-and-shutdown.md) | AW09~11 outbox·실제 부재·drain/join |
| [source·수용 계획](review-and-acceptance.md) | AWR-R01~10·AWR-A01~28 미실행 계획·후속 gate |

조사 기준: Go `983195ee433cab5eaf681729714990a8d2fc5061`, Context `d6eb79cb7b4308b21e2787c3387955476f29a78c`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, integration `171834cce4e42ed2fe6e3960d3849f8a37522c1c`.
선행 [Go #51](https://github.com/refinvest-dev/trading-review-api/pull/51)의 merge를 확인했다.
Core snapshot #131은 조사 시 open이다. 새 main 계약 sync/E2E를 실행하거나 이전 성공을 새 Analysis 업무 검증으로 승계하지 않는다.

정본은 Context [Job protocol](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md),
[Input identity](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md), [Result integrity](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md),
[Delivery](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md), [Lifecycle](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_DATA_LIFECYCLE.md),
[Persistence](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_PERSISTENCE.md)다. 기존 wire의 core* 이름·원 hash/enum은 유지한다.
Normalization Worker의 계층/조립 원칙은 참고하되 create replay·grant/retry·runtime 삭제 계약을 그대로 복사하지 않는다.

## 실행 단계와 저장 checkpoint

| 단계 | 입력·결정 | 영속 결과 |
|---|---|---|
| AW01 claim | due dispatch/preparation·finite Go lease | claim owner/token/version·원 Run/intent 식별 |
| AW02 prepare/bind | 현재 source 권위·bounded export·두 Artifact 검증 | once-only pair/identity/hash·adoption receipt |
| AW03 submit/reconcile | 고정 create key/stable fingerprint·실제 응답 종류 | 원 job binding/receipt 또는 known reject/UNKNOWN |
| AW04 poll | 현재 job/Run/pins·검증한 status 관측 | current attempt/revision·nextDue·원 cutoff·terminal 관측 |
| AW05 grant action | queued replacement 또는 committed failure retry | 고정 update key/body·최초 receipt·해소 상태 |
| AW06 retry/terminal | 단계별 budget·정본 failure/Metric 상태 구분 | retry due 또는 승인 terminal·안전한 운영 이상 |
| AW07 receive/verify | 정확 descriptor/bytes·bounded sealed stage | transport/내용 검증 receipt·원 incarnation |
| AW08 publish | current Guard/claim·일반 또는 prepared 경로 | 결과/Run/pointer·disposition/ACK 원자 commit |
| AW09 ACK | commit된 고정 outbox | 같은 ACK delivery/expiry·incident checkpoint |
| AW10 cleanup/control | 삭제/실패/미채택 자원의 정당한 제어 권한 | 취소 관측·실제 부재/미확인 component checkpoint |
| AW11 shutdown | admission 중단·단계별 제한 drain/join | lease/UNKNOWN/자원 책임의 재시작 가능한 상태 |

단계 번호는 독립 scheduler/11개 interface를 강제하지 않는다. Analysis application이 판단하고 inbound Worker adapter는
tick·동시성 상한·종료 신호를 변환한다. platform은 기술 transport/DB/설정만 소유한다.
queue-only claim Tx를 commit한 뒤 새 parent-first Tx에서 검증한다. 외부 I/O·대기·JSON parser를 business Tx 안에 넣지 않는다.
Tx-bound capability는 callback 안에서만 쓰고 단계 사이에는 작은 immutable receipt/reference만 전달한다.

## identity·counter·시계

| 값 | 의미와 규칙 |
|---|---|
| AnalysisRunID/dispatch/create key | 한 durable 접수/원 외부 생성 의도. transport replay로 새 Run/key를 만들지 않음 |
| preparation incarnation/input binding | 미채택 후보·현재 준비 권한과 once-only semantic pair. 서로 다른 축 |
| Go claim nonce/version/expiry | Go 단계의 저장 권한. 재선점 시 교체하며 Compute attempt를 증가시키지 않음 |
| Compute attempt/token | 계산 attempt. committed retryable failure 뒤 승인 START_RETRY_ATTEMPT만 증가 |
| Compute leaseGeneration | Compute 실행 소유권. heartbeat/reclaim과 Go dispatch lease를 혼용하지 않음 |
| grantRevision/update key/fingerprint | 하나의 grant 변경과 그 최초 receipt. 요청 전체의 locator/expiry도 fingerprint에 포함 |
| submit/poll failure·download/ACK/cleanup counter | 단계별 budget. 정상 poll·SDK 재전송·Compute attempt를 같은 count로 합치지 않음 |
| HTTP timeout/Worker operation deadline | 한 호출/단계 자원 한도. durable 작업 취소나 Run hard deadline이 아님 |
| retryCutoffAt | Compute job 생성+PT24H. preparation/접수 시각·updatedAt·Go 재기동으로 재설정하지 않음 |
| grant expiry | 각 원격 접근 권한. semantic Artifact/hash는 불변이고 create replay로 기존 grant가 바뀌지 않음 |
| payload expiresAt/ACK receipt TTL | 결과/ACK의 제한 수명. retained Go 결과의 접근 TTL과 다름 |
| spool/orphan·삭제 수명 | 각 자원/정책 원 anchor. lease 만료나 새 scan으로 시작 시각을 계속 연장하지 않음 |

정본 ANALYTICS_RETRY_V1은 최초 포함 최대 3 attempt·Compute 생성부터 24h·1s/2s/4s backoff와 최대 250ms jitter다.
이는 기존 계약이며 미채택 Go preparation/503-before-create/cleanup 예산을 대신하지 않는다.
Compute lease PT60S·heartbeat 최대 PT20S 간격도 Compute 계약이다. Go 단계별 lease/renew/timeout 수치는 아직 확정하지 않는다.
정책/clock 경계는 저장 문서의 post-lock 기준을 따르고 token/hash에 들어간 원 시각을 반올림하지 않는다.
process 안의 단조 timer와 DB/JSON에 저장한 UTC anchor를 구분한다. 재기동 뒤 elapsed를 새 timer 시작부터 다시 세지 않는다.

## Go 소비자·상태 경계

```go
// 설명용 application/inbound 경계 단편. 실제 선언/compile 검증이 아니다.
type ReconcileCommand struct { Limit int }
type ReconcileResult struct { Handled int }
type Reconcile func(context.Context, ReconcileCommand) (ReconcileResult, error)
```

Limit는 검증한 양수 상한이며 무제한 claim을 뜻하는 0 sentinel로 사용하지 않는다.
Handled는 처리한 단계 수이며 완료 Run 수나 전체 batch 성공을 뜻하지 않는다. 실패 항목은 자기 durable checkpoint/error로 구분한다.
작은 소비자 interface/함수를 사용하고 BaseWorker·generic Result·모든 Use Case interface를 강제하지 않는다.
HTTP req/res·pgx.Tx·module root·장기 stream/SDK handle은 Command/Result에 넣지 않는다.
도메인은 lease timer/SDK를 모르고 application이 typed 오류·원 receipt로 순서를 결정한다.

Go Run 4상태·Compute job 5상태·attempt retry·Metric availability·private preparation·ACK/cleanup은 별도 축이다.
MISSING_CAPABILITY/INSUFFICIENT_SAMPLE/NOT_APPLICABLE·실제 0·Finding=[]는 정상 완료 Metric 표현이며 job 실패로 바꾸지 않는다.
unexpected Compute CANCELLED의 접근 가능한 public Run terminal projection은 AP05 gate다. 새 enum/임의 FAILED 매핑을 만들지 않는다.
Worker는 원 브라우저 JWT/context를 저장하지 않는다. durable owner/source와 검증한 service/control 권한·현재 Member/data Guard를 사용한다.
Worker authority의 실제 profile/쓰기 선형화는 후속 gate이며 owner 문자열·과거 DTO 자체가 권한은 아니다.


## job 생성 이후의 설계와 순서

2026-12-25에 D13·D14·D10 **설계 결정 문서**를 썼다. 구현이 아니며, 이 README와 AW04~09 후보 문서가 다르게 말하는 곳은 새 문서를 따른다.
단위 번호는 D9의 U1~U5에 잇는다. U6은 [격리 구현](../../../engineering/ANALYSIS_POLL_VERIFICATION.md)했다(2026-12-25).
U8도 [격리 구현](../../../engineering/ANALYSIS_RESULT_STORAGE_VERIFICATION.md)했다(2026-12-25).
U7도 [격리 구현](../../../engineering/ANALYSIS_RENEWAL_VERIFICATION.md)했다(2026-12-25).
U10은 sealed stage까지 [격리 구현](../../../engineering/ANALYSIS_RESULT_RECEIPT_VERIFICATION.md)했다(2026-12-25).
U9도 [격리 구현](../../../engineering/ANALYSIS_COMPLETED_RUN_VERIFICATION.md)했다(2026-12-25).
U11도 [격리 구현](../../../engineering/ANALYSIS_PUBLICATION_VERIFICATION.md)했다(2026-12-25).
U12는 U5의 Worker 모드에 U6~U11을 연결해 [실제 Compute로 확인](../../../engineering/ANALYSIS_PIPELINE_VERIFICATION.md)했다(2026-12-25, 모드 기본 꺼짐).
U13도 [격리 구현](../../../engineering/ANALYSIS_RESULT_READ_VERIFICATION.md)했다(2026-12-26, 미연결).
U14도 [격리 구현](../../../engineering/ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md)했다(2026-12-26, 미연결). 이로써 U6~U14가 모두 격리 구현됐다.

| 순서 | 단위 | 선행 | 상세 |
|---|---|---|---|
| 1 | U6 poll·terminal 반영 | U3 | [D13](poll-grant-and-retry.md#구현-후속-단위) |
| 1 | U8 결과 저장 schema와 삭제 확장 | U4 | [D14](result-publication-and-ack.md#구현-후속-단위) |
| 2 | U7 grant 갱신·재시도·파일 유실 | U6 | D13 |
| 2 | U9 완료 Run의 상태·목록 표현 | U8 | [D10](result-reads.md#d10-6-완료-run의-상태목록-표현) |
| 2 | U10 결과 수신·검증·staging | U6, U8 | D14 |
| 3 | U11 발행·최신 포인터·ACK | U9, U10 | D14 |
| 4 | U12 Worker 연결·실제 Compute·크기 측정 | U7, U11 | D14 |
| 4 | U13 Review·Metric 조회 | U11 | [D10](result-reads.md#구현-후속-단위) |
| 5 | U14 ReviewUnit 목록·상세 | U13 | D10 |

순서 번호가 같은 단위는 서로 기다리지 않는다. 삭제(U8)와 완료 표현(U9)은 발행(U11)보다 먼저여야 한다.

Context에 먼저 올릴 질문: [C7](poll-grant-and-retry.md#context에서-먼저-정할-것)(생성 확인 뒤 끝낼 수 없는 Run의 종료),
[C8](result-publication-and-ack.md#context에서-먼저-정할-것)(Book 응답의 `latestAnalysisRunId`),
[C9](result-reads.md#context에서-먼저-정할-것)(실측 응답이 중계 한도를 넘을 때, [결정 자료](metric-response-size.md)).
같은 자료가 손실이 잦은 분석의 결과가 Compute 한도를 넘는 문제를 [C10](result-size-limit.md)으로 제안한다.
C9·C10은 [ADR-107](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md)이 정했다(2026-12-26). [결과 V2 검증](../../../engineering/ANALYSIS_RESULT_V2_VERIFICATION.md)과 [pair 저장·조회](../../../engineering/ANALYSIS_PAIR_READ_VERIFICATION.md), [접수의 거래 수 한도](../../../engineering/ANALYSIS_TRADE_LIMIT_VERIFICATION.md)를 격리 구현했다. Compute의 V2 생산과 자릿수 문제도 끝났다([compute-api#142](https://github.com/refinvest-dev/compute-api/pull/142)·[#143](https://github.com/refinvest-dev/compute-api/pull/143)). API Main의 [선택 설정](../../../engineering/ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)은 기본 꺼짐이다.
ADR-106이 다음 차수로 미룬 거래의 근거 조회는 [C11](review-unit-evidence.md)로 제안했고 [ADR-108](https://github.com/refinvest-dev/context/blob/6b0a1c7659a7ab0805b34089afa4467bc27e6e99/docs/TRADING_REVIEW_UNIT_EVIDENCE_POLICY.md)이 채택했다(2026-12-27). Go는 [격리 구현](../../../engineering/ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md)했다(2026-12-28, 기본 꺼짐).
근거 조회 연결 시험에서 드러난 원본 행 hash의 정의 차이는 [C12](source-row-hash.md)로 제안했고 [ADR-109](https://github.com/refinvest-dev/context/blob/8c7c05f00d4cddd7538d24d0c4764dea01ae859f/docs/DECISIONS.md)가 채택했다(2026-12-28). 계약을 실제 값에 맞췄으므로 Go code는 바꾸지 않는다.

## 후속 저장 Port·SQL 상세화

[Analysis 저장 Port/SQL](../analysis-persistence/README.md)에 AW01~11의 소비자 메서드/receipt·CAS·
request/논리 fence·claim epoch/row version·stage/공개/ACK/control·FK/index 후보와 source 8건을 연결했다.
새 APC-A01~16·SQL/EXPLAIN/DB 실행은 미실행이며 위 Worker의 28개 계획·Analytics absence/정책 gate는 유지한다.
