# Normalization Worker 실행 명세 검토안

상태: **구현 전 설계 후보**. 현재 Go Worker는 standby이며 업무 job/HTTP·이 문서의 실행 능력은 추가하지 않는다.
기준: Go `9e27749007466509b6d07959b8040bfe30f0bf1c`, Core `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`.
[Domain](../importing-domain/README.md) → [9개 Use Case](../importing-usecases/README.md) →
[저장/Tx](../importing-storage/README.md)에 이어 내부 비동기 실행을 상세화한다.
제품 상태·wire/hash·retention은 Context [API](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_API.md),
[Persistence](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md), [Result Delivery](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_NORMALIZATION_RESULT_DELIVERY.md),
[Runtime Deletion](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_RUNTIME_DELETION.md)이 우선한다. ADR-071/074/075/076 초안을 채택하지 않는다.

## 문서 지도와 소유권

| 문서 | 내용 |
|---|---|
| 이 문서 | 실행 단위·counter/clock·Go runtime/Port 경계 |
| [제출·grant·poll](submission-grants-and-polling.md) | W01~W04, 최초 제출/UNKNOWN·grant CAS·job retry |
| [결과·발행](results-and-publication.md) | W05~W07, spool/transport·staging·검증·원자 공개 |
| [ACK·삭제·종료](ack-cleanup-and-lifecycle.md) | W08~W10, ACK·실제 부재·drain/관측 |
| [source 리뷰·수용 계획](review-and-acceptance.md) | NWR-R01~R10, NWR-A01~A28 미실행 |
| [Go 인수 설계](go-takeover-plan.md) | 2026-12-18 결정 반영, source 대조, 구현 순서 S0~S6와 전환 조건 |
| [결과 V2와 보충 입력 발행](result-v2-supplement.md) | 구현 순서 1~7단계 반영, 배포 값은 V1이고 V2 선택(8단계)은 전. 결과 쌍 고정, 보충 입력 검증·원자 발행, V2 선택 전환. NV2 항목 전체의 수용 판정은 하지 않음 |

TradingRecord application이 Session 소속 Run·dispatch·정규화 ACK의 업무 판단을 소유한다.
inbound Worker adapter는 tick/중단·동시 실행 상한만 변환한다. platform은 HTTP/DB/설정/관측의 기술 능력만 제공한다.
Analysis analytics Worker는 별도 consumer/protocol이다. normalization의 202 replay·grant 방식을 그대로 재사용하지 않는다.
복합 재처리 staging은 Workflow의 최종 공개 권위에 참여하고 이 Worker가 R2를 먼저 일반 공개하지 않는다.

## 실행 단위

각 카드는 **Tx claim/준비 → commit → 외부 작업 → 새 Tx 재검증/CAS**를 기본으로 한다.
queue-only claim을 잡은 채 parent를 기다리지 않는다. Tx-bound capability는 scope가 끝나면 폐기하고 새 Tx에 재사용하지 않는다.
외부 호출·대기·spool/parser를 DB Tx에 넣지 않는다. 단계 사이 결과는 작은 immutable receipt·descriptor/opaque resource 참조다.

| 카드 | 실행 결과/영속 checkpoint |
|---|---|
| W01 claim/prepare | 현재 scope 검증·durable dispatch/최초 create 요청 identity |
| W02 submit/reconcile | accepted job binding / known reject / UNKNOWN 보류·복구 |
| W03 status/grant | 검증된 status·고정 update key/body·receipt·attempt/revision |
| W04 retry/terminal | 독립 counter/budget·nextDue·Session 실패/입력 거부·audit |
| W05 receive | descriptor와 원 bytes 검증·보호된 spool |
| W06 stage/verify | bounded items·exact binding·검증 완료 checkpoint |
| W07 publish | Revision/Session/Run/Book pointer·disposition/ACK 원자 공개 |
| W08 ACK | commit된 동일 ACK 재전송·claim/CAS 상태 |
| W09 cleanup/delete | 실제 자원 부재·고정 checklist의 현재 generation checkpoint |
| W10 host lifecycle | 신규 claim 중단·bounded drain/join·재시작 가능 checkpoint |

## ID·counter·시계는 각각 구분

| 값 | 소유·의미 | 보존/변경 |
|---|---|---|
| Run ID / retryOf | Session 실행 이력 | 사용자 명시 Retry는 새 Run. 기존 Run 부활 금지 |
| dispatch ID / computeKey | 한 Compute job 생성 의도 | 생성 replay에서 고정. terminal job 재시도는 새 dispatch/key·lineage |
| attemptToken / currentAttempt | 승인된 계산 attempt | grant action에 따라 유지/새 token. Worker claim nonce와 다름 |
| lease owner/token/version | 각 queue claim의 저장 권한 | 재선점마다 새 식별. 동일 process 이름만으로 이전 claim 인정 금지 |
| grantRevision/update key | Compute CAS·독립 요청 receipt | revision 단조 증가, 한 update의 key/body는 timeout/crash에도 동일 |
| submit claim / pollFailure / resultAttempt / ACK attempt | 독립 실패/시도 예산 | 정상 poll과 오류를 섞지 않음. 단계 진입/재시작으로 실패 이력 초기화 금지 |
| request/transport timeout | 한 호출·stream의 자원 한도 | 긴 job deadline/취소 요청이 아님 |
| lease expiry / heartbeat | 현재 claim 복구·fencing | 계산 완료/실제 부재 증거 아님 |
| retry elapsed / nextDue | Run/ACK의 pin된 retry policy | 현재 config/재기동으로 시작 시각 연장 금지 |
| grant wait deadline/cutoff | Compute가 DB 시각으로 고정 | status 조회·중복 update로 연장 금지 |
| payload expiry / raw TTL | 결과 다운로드 / 원본 접근 수명 | 서로 다른 scope·원 anchor 유지 |

Core 관측값인 claim 45초·result lease 15분·poll 5초·HTTP read timeout 20초는 Go 고정 계약이 아니다.
실제 stage 처리·호출/cleanup 상한과 lease 관계를 검증해 설정한다. lease 갱신을 도입하면 현재 nonce/version·만료 전 CAS와
heartbeat 중단/join을 설계하고 단순 timer로 무한 연장하지 않는다. source에 없는 renew API를 이미 구현했다고 하지 않는다.
ADR-071의 Analytics hard deadline이나 일반 Backtest의 10분 제한을 Normalization에 가져오지 않는다.

## Go 소비자와 runtime

```go
// 설명용 scheduler/application 경계 fragment. 실제 선언·compile 검증이 아니다.
type ReceiveCommand struct { Limit int }
type ReceiveResult struct { Handled int }
type Receive func(context.Context, ReceiveCommand) (ReceiveResult, error)
```

실제 consumer가 쓰는 함수/작은 interface만 만든다. 모든 Worker에 BaseWorker/UseCase interface·generic Result를 강제하지 않는다.
Command/Result에 pgx.Tx·module root·HTTP req/res·장기 stream을 담지 않는다. SDK 오류는 outbound에서 safe typed 의미로 바꾸고
application은 재시도/실패를 결정한다. scheduler가 모든 error에 작업 전체를 재실행하면 외부 효과가 중복된다.
HTTP browser ctx는 durable 접수 뒤 Worker에 저장하지 않는다. Worker는 process lifecycle에서 제한된 operation ctx를 만들고
trace correlation만 안전하게 연결한다. raw token·signed URL·거래 payload를 ctx/log에 넣지 않는다.

고정 크기 worker pool·role별 claim 상한과 spool/DB/HTTP 동시성 budget을 조립부에서 정한다. batch 20개를 20 goroutine으로
자동 해석하지 않는다. handler/Tick이 끝난 뒤 숨은 goroutine·미종료 reader가 남지 않아야 한다.
현재 runtime의 shutdown/ErrUndrained는 [16번](../../architecture/16-runtime-foundation.md)을 따른다.
업무 Job/Worker ready 활성화는 실제 binding·정책·수용 조건 확인 이후다.

근거: [Scheduler](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/compute/src/main/kotlin/com/refinvest/core/tradingreview/adapter/compute/TradingNormalizationDispatchScheduler.kt)·[Dispatch](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/dispatch/DispatchTradingNormalizationService.kt)·[Poll](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/poll/PollTradingNormalizationService.kt)·[Runtime](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt)·
[Result processor](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingNormalizationResultProcessor.kt)·[ACK](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingNormalizationAcknowledgementService.kt)·[Compute Worker](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/normalization_worker.py).

## 후속 Port·SQL 상세 계약

[Import 저장 Port/SQL](../importing-persistence/README.md)은 Worker 실행의 원칙을 P01~P14의 메서드·receipt/오류·
Tx/CAS/counter·source 제약/index·전체 lock graph로 연결한다. 새 IPC-A01~16은 미실행이며
SQL/DDL 실행·운영 채택·Go 업무 구현은 아니다. 기술 우선안/물리 검증·인계의 후속 조건을 구분한다.
