# AUC-01 — RunTradingAnalysis

상태: [Use Case 카드](README.md). AP01의 request/logical/source semantics는 [계약 후보](api-mapping.md)이며 현재 정책을 바꾸지 않는다.

| 항목 | 상세 |
|---|---|
| 목적/소유 | exact published Revision·Config/VersionSet에 고정된 분석을 durable 접수. Analysis command |
| Command | 검증한 owner/actor scope, RevisionID, public idempotency key, 필수 Config, optional requested AnalyticsVersionSet, publishAsLatest 의도 |
| Result | AnalysisAdmissionResult: RunID·New/Replay/Existing receipt·확정 pin/접수 사실. mutable Root/HTTP status 없음 |
| public req/res | POST `/ledger-revisions/{ledgerRevisionId}/analyses`, RunTradingAnalysisRequest→TradingAnalysisRun, 현재 202 |
| 필수/기본 | analysisConfig 필수·추가 key 금지. analyticsVersionSet omitted/null은 새 접수 시 exact current 선택·pin. publishAsLatest omitted=true |
| 소비 Port | Record Revision/Guard/V2 proof, exact version/config registry, Run/Dispatch/멱등 admission 능력, 신규 ID 생성 능력 |
| Tx | 짧은 접수 Tx에서 Run PENDING+Dispatch+원 pin/멱등 receipt. Compute/Storage 호출 없음 |

## 접수 순서와 replay

1. strict request·service/delegation/operation·현재 authority 검증 후 Record 공개 경계로 owner/Account/Book/Revision·현재 접근을 확인한다.
   archive/read 정책 DRAFT가 새 분석 admission을 허용한다고 보지 않는다. foreign/없는/삭제/미공개는 승인 의미로 거절한다.
2. 독립 검증된 V2 publication proof/불변 input availability를 확인한다. proof 없는 V1/legacy는 현재 422 ANALYTICS_INPUT_UNAVAILABLE이며
   Run/artifact/dispatch를 만들지 않는다. zero-unit V2는 유효할 수 있다. request 내에서 대형 manifest 전체를 다시 계산하는 것을 요구하지 않으며
   bounded eligibility proof를 제공할 수 없는 legacy는 인계 gate다. count=0을 supplement 부재로 단정하지 않는다.
3. 원 request identity/known key mapping을 preflight로 조회하고 최초 resolved config/version/publish 의도를 복구한다.
   이 읽기나 존재하는 receipt만으로 최종 Replay/Existing·payload conflict를 응답하지 않는다. 4번 동일 Tx current Guard 뒤 semantic 비교로 판정한다.
   replay에서 오늘 current를 다시 선택해 fingerprint를 바꾸지 않는다. 새 접수만 exact availability·V1 Config 전체 형식을 확인한다.
4. 동일 실제 Tx의 소비자 능력으로 namespace fence→검증된 Account control carrier→Account/Book/필요 parent lock→현재 Guard→semantic claim을 수행한다.
   기존 Import의 lock graph와 전 write 참여를 검토하며 fence 선점과 Guard 뒤 payload 비교를 혼동하지 않는다.
   신규 RunID는 Application에 주입된 Snowflake 능력으로 준비하되 미채택 ID/gap이 생기는 것과 durable 접수는 구분한다.
5. New일 때 source/config/version/result pair·publishAsLatest·실행/전달 policy와 owner/삭제 proof를 고정하고
   Run PENDING/QUEUED + PrepareInput dispatch + request/logical mapping을 commit한다. Replay/Existing은 원 Run을 반환하고 신규 dispatch/Artifact를 만들지 않는다.
6. commit 뒤 현재 owner/Guard 아래 Run 응답을 조립한다. Worker가 먼저 진전한 현재 상태도 같은 202 schema로 반환할 수 있는 방향을 검토한다.
   최초 PENDING 강제·Compute create의 202/200 status 복사를 하지 않는다. 접수 뒤 응답 유실/조회 실패는 접수 rollback 증거가 아니다.

AP01은 omitted/null/명시 VersionSet와 publishAsLatest의 동등성, public key와 logical key의 exact projection/source binding을 확정해야 한다.
같은 key 다른 publish 의도는 payload conflict다. 다른 key로 같은 계산을 요청할 때 publish 의도가 다르다고 기존 Book pointer를
즉시 바꾸거나 원 pin을 덮지 않는다. 후보는 최초 의도 보존·다른 의도는 명시 conflict/별도 전환 설계다.
다른 Revision에 같은 content/hash가 있다고 기존 Run의 ledgerRevisionId를 재라벨하지 않는다.
같은 key terminal FAILED도 원 Run replay이며 새 key/Run으로 자동 retry하지 않는다. 새로운 사용자 요청의 failed logical-key 재접수 정책은 AP01에서 별도 확정한다.

## Worker의 입력 준비와 once-only binding

이 부분은 AUC-01이 생성한 durable 작업의 후속 단계이며 새 public Use Case/endpoint가 아니다.
이전 Domain의 Artifact 선준비 우선안은 대량 Reader/Storage IO가 admission timeout과 연결되므로 다음 방향으로 보완한다.

| 단계 | 영속 상태/수명 | 검증 |
|---|---|---|
| admit | Run PENDING/QUEUED·source/config/version/policy 고정, input binding absent·preparation pending | absent는 명시 미준비 checkpoint이며 손상/빈 hash를 의미하지 않음 |
| prepare | Worker lease/원 preparation identity 아래 Record 공개 source를 bounded read, 두 artifact를 Tx 밖 생성/검증 | 현재 Guard·V2 actual 참조/fee/PnL/manifest·same source pin, adoption/cleanup 기록 |
| bind | 짧은 Tx에서 현재 claim/Run/source/Guard·expectedVersion을 비교하고 두 artifact descriptors+inputIdentity/inputHash를 한 번 함께 고정 | 둘 중 하나/빈 hash·different incarnation 재bind 금지. Existing이면 원 binding만 사용 |
| create | 완전 binding·durable 원 create request/key/attempt/grants를 확인한 뒤 Compute 호출 | create 전 필수 hash/bytes/pair가 모두 존재, grant TTL·current proof 확인 |

새 Artifact 준비 실패·재시작은 원 preparation identity/checkpoint로 복구한다. Record source가 바뀌거나 proof가 파손된 경우
admission 당시 V2 거부와 구분해 승인된 Run failure/운영 이상으로 처리한다. 요청이 끝났다는 이유로 준비 Worker를 취소하지 않는다.
두 artifact binding·등록/권한·cleanup ownership은 분석별 intent로 기록하되 실제 정본 artifact bytes/참조를 불필요하게 재생성하지 않는다.
공유/content-addressed artifact는 다른 Run의 채택을 확인하기 전 삭제하지 않는다. commit UNKNOWN·lease 교체 뒤 미채택이라고 추정해 purge하지 않는다.
현재 Locator/expiry는 inputHash 밖이며 grant-update fingerprint 안이다. 재시도 때 semantic/artifact pin을 재계산/교체하지 않는다.

Compute capacity 503은 이미 접수된 Run의 Worker backoff/recovery 문제다. 원 브라우저 요청을 Compute acceptance까지 잡거나
이미 commit된 접수를 미접수 503으로 되돌리지 않는다. 실제 route gate/DB unavailable처럼 접수 전 실패와 구분한다.
입력 준비의 retry/backoff·Go lease·실행/cleanup budget은 아직 미확정이며 Worker 구현 전 명세 gate다.
Compute의 24h retry cutoff는 Compute Job 생성부터의 계약이므로 Job이 아직 없는 PENDING 준비에 적용되지 않는다.
이를 Run.createdAt 기준으로 복사하거나 Worker 재시작으로 준비 수명을 무제한 연장하지 않는다.
필요한 예산/실패·취소/재접수 의미를 별도 정책으로 확정하며 외부 동작 변화는 Context에서 먼저 채택한다.
새 hard deadline/무기한 retry를 만들지 않고 채택한 실행 정책·expiry·현재 Guard를 적용한다.
이 단계의 input binding은 Run 생성 시점과 분리되므로 New/Restore/저장 검증에서 pending/준비 완료를 구분해야 한다.
