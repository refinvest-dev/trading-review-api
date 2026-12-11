# 삭제 실행·component 증거·완료 checkpoint

상태: [저장 설계](README.md)의 WUC-03 기술 우선안. Worker 설정과 외부 I/O·완료 저장은 후속이다.
정본 [Normalization runtime 삭제](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_RUNTIME_DELETION.md)와 Analytics의 계약 공백을 구분한다.
[Book 선점과 재개 조회](../../../engineering/BOOK_DELETION_WORKER_LEASE.md)는 기존 lease·checkpoint 컬럼에 격리 연결했다.
[취소 단계 시작](../../../engineering/BOOK_DELETION_CANCELLATION.md)은 원 Book 요청을 같은 lease 아래 조건부 전이한다.
[Normalization 작업 계획](../../../engineering/BOOK_DELETION_RUNTIME_PLAN.md)은 live Account와 Book을 잠근 뒤 접수의 Run 작업 집합을 읽는다.
[Normalization Run 실행](../../../engineering/BOOK_DELETION_NORMALIZATION_RECEIPT.md)은 Tx 밖에서 Compute를 호출하고 Run별 결과를 조건부 저장한다.
[재시도와 기한 초과](../../../engineering/BOOK_DELETION_EXECUTION_FAILURE.md)는 시작·정규화 취소 단계에서 의존성 backoff와 `FAILED` 저장을 적용한다.
[Run 작업공간 정리](../../../engineering/BOOK_DELETION_RUN_COPY_VERIFICATION.md)는 해당 Run의 Normalization 부재 확인 뒤, 기존 Core workspace를 잠그고 실제 부재를 확인한다. 해당 `RUN` 행의 증거까지 저장하며 전체 `TEMPORARY_COPIES`에는 다른 copy·Revision·legacy spool의 증거도 필요하다.
[Go 업로드 후보 정리](../importing-storage/artifacts-publication-and-ack.md#프로세스-중단-뒤-후보-재조정)는
Book Guard 아래 새 후보를 차단하고 기존 후보의 staging·미채택 Object·discard 경로가 비었는지 확인한다.
복구 Worker는 Book tombstone을 관찰하면 해당 저장소 후보를 TTL 전에 처리할 수 있다.
[Session 업로드 사본 정리](../../../engineering/BOOK_DELETION_SESSION_COPY_VERIFICATION.md)는
Core의 `UPLOADS:<sessionId>` 작업공간을 정리한다. 후보 원장, Core의 플랫 staging과 해당 업로드 경로,
Go의 Session staging·discard를 모두 확인한 경우 해당 `SESSION` 행에 부재를 기록한다.
[Raw 슬롯·Artifact 사본 정리](../../../engineering/BOOK_DELETION_ARTIFACT_COPY_VERIFICATION.md)는
선행 Session 증거와 고정 locator를 검증해 해당 `RAW_SLOT`·`ARTIFACT` 행을 기록한다.
채택된 원본과 key는 각각의 purge 작업을 따른다.
[Revision과 Core 레거시 spool](../../../engineering/BOOK_DELETION_REVISION_SPOOL_VERIFICATION.md)은
캡처된 Revision 파일과 인계받은 JVM temp root의 부재를 검증해 기존 항목 증거에 저장한다.
[TEMPORARY_COPIES 집계](../../../engineering/BOOK_DELETION_TEMPORARY_COPIES_CHECKPOINT.md)는
현재 lease 아래 항목과 접수 당시 작업 집합을 검증하고, 자체 부재 증거와 하위 삭제 조건이 충족되면
체크포인트를 기록한다. [COMPUTE_RUNTIME 집계](../../../engineering/BOOK_DELETION_COMPUTE_RUNTIME_CHECKPOINT.md)는
접수 때 고정한 Session·Run·attempt·dispatch와 정규화 부재 증거를 확인한다. Analysis·재처리
또는 하위 삭제의 부재 증거가 해결되지 않으면 보류한다.

## 네 단계와 영속 자료

| 단계 | 입력/검증 | 저장·반환 |
|---|---|---|
| claim Tx | due/nonterminal·current lease·원 실행 carrier | finite lease·새 claim epoch/nonce·원 request/phase 참조. 없는 작업은 정상 |
| parent-first plan Tx | 원 control 관계·현재 claim/row version·generation·closure/checklist·dependency coverage | bounded item identity·고정 I/O intent·필요 resource reservation·plan/effect ref·재개 위치 |
| Tx 밖 I/O | commit된 exact item/locator/incarnation·허용 control/operation budget | validated Pending/absence/effect proof 또는 typed dependency 오류 |
| fresh finish Tx | 같은 parent/control·원 plan/effect·현재 claim/lease/version·응답 identity/coverage | 항목 proof·모듈 checkpoint·Record 진행/완료 또는 실패·due/lease 처리의 원자 receipt |

한 tick이 전체 scope를 처리할 필요는 없다. Root는 bounded 상태·plan ref만 보유하고 work items는 bounded page로 읽는다.
plan 생성/lease 보유는 원격 삭제가 성공했다는 증거가 아니다. Tx capability·Root·http.Request/JWT·취소된 요청 Context를 I/O에 보관하지 않는다.
외부 작업은 process 수명에서 파생한 제한 Context를 사용하고 원 durable identity·현재 control은 단계마다 검증한다.

## item과 component proof

item proof 후보는 request/원본 관계·owner/scope-generation·component·원 resource incarnation·plan/effect ref·검증 시각·proof 종류/범위를 결속한다.
원격 receipt는 strict decoder/Adapter에서 exact identity·현재 계약을 검증한 뒤 내부 의미로 변환한다. exported struct/boolean 소유는 authority 증명이 아니다.
동일 item/같은 proof replay는 Existing, 내용/세대가 다른 receipt는 conflict/integrity다. 부분 proof를 전체 component로 확대하지 않는다.
finish에서 여러 item 중 하나의 저장이 실패하면 해당 Tx 전체 rollback하고 원 receipt로 복구한다. 이전에 확정된 다른 batch 증거는 보존한다.

| component | 전체 완료를 정당화할 자료 | 충분하지 않은 것 |
|---|---|---|
| PRIMARY_DATA | 고정 closure의 모듈 소유 rows/index/stage purge·참조 정리·허용 latest pointer와 같은 DB 변경, exact absence 재검사 | root DELETE row count·cascade가 모든 모듈을 처리했다는 가정 |
| DERIVED_RESULTS | 영향 Analysis/result/evidence/private output·관련 copy의 모듈별 coverage와 실제 정리 | published-only 목록·Analysis public status·부분 descriptor 삭제 |
| RAW_OBJECTS | 고정 owner/locator/incarnation의 live object 부재·새 write 차단 proof | delete 접수·DB locator NULL·한 번의 빈 listing |
| RAW_KEYS | 해당 DEK/접근 key·권한 제거와 정해진 key 철회 의미 | raw row 삭제·새 grant만 중단 |
| TEMPORARY_COPIES | spool/input/export/workspace/orphan·진행 write의 종료/부재와 원 coverage | 프로세스 재시작·TTL 도래·directory snapshot만 확인 |
| COMPUTE_RUNTIME | 해당 feature의 late-create fence·job/attempt/grant/payload/실행 자원 종료·actual-absence receipt | cancel 202/CANCELLED·lease/TTL 만료·404·ACK 204 |

Raw-only의 required checklist에는 retained ledger/analysis purge를 넣지 않는다. zero target/NOT_APPLICABLE은 고정 coverage의 결과여야 한다.
미구현 Adapter/모듈을 건너뛰는 의미로 쓰지 않는다. 필수 item이 없더라도 inventory 완전성·재생성 차단이 미확인이면 component absent가 아니다.

## Normalization과 Analytics

Normalization은 원 Run/Session/sourceDeletionGeneration과 deletionRequestId/해당 scope generation을 고정해 같은 PUT을 재전송한다.
job ID 없는 create UNKNOWN도 Run tombstone으로 fence한다. PENDING은 정상 대기이며 dependency failure가 아니다.
ABSENT 응답의 전체 identity·verifiedAbsentAt/state를 검증한 뒤 현재 claim/control 아래 기록한다.
원 sourceGeneration을 parent 숫자의 max로 바꾸지 않는다. 다른 request/remediation receipt는 각 request identity로 검증한다.
원격 tombstone/receipt의 유한 보존·late create 가능 창은 원 source 계약/인계와 함께 검증하고 영구 replay를 가정하지 않는다.

Analytics에는 동등한 원격 actual-absence/late-create fence 계약이 없다. 이미 알려진 job의 cancel/status/cleanup도 전체 scope 부재를 증명하지 않는다.
Normalization DTO를 이름만 바꿔 사용하지 않고 COMPUTE_RUNTIME 미확인을 유지한다. 이는 WF-G06/WR-G06의 제품/환경 gate다.
local FAILED·삭제 의도만으로 새 stale ACK 사유를 만들지 않는다. 이미 commit된 PERSISTED ACK는 뒤 삭제로 바꾸지 않으며
정당 control ACK를 정상 ACTIVE Guard에 묶어 영구 정지시키지 않는다. ACK 완료는 runtime 전체 부재가 아니다.

## DB purge와 단계 전이

[Book의 PURGING_PRIMARY 진입](../../../engineering/BOOK_DELETION_PRIMARY_PURGE_ENTRY.md)은
현재 lease에서 `COMPUTE_RUNTIME`과 `TEMPORARY_COPIES`를 검증하고 phase를 전이한다.
[Book의 PRIMARY_DATA](../../../engineering/BOOK_DELETION_PRIMARY_DATA.md)는 선행 증거와 같은 작업 집합을
다시 대조하고 Record 행의 부재를 확인한다. [DERIVED_RESULTS와 PURGING_OBJECTS 진입](../../../engineering/BOOK_DELETION_OBJECT_PURGE_ENTRY.md)은
Book이 제거된 뒤 원 요청과 tombstone으로 Record의 파생 결과 부재를 검증한다. 각 모듈이 자기 rows를 지우고 checkpoint한다.
교차 pointer/closure 정리는 같은 Workflow Tx이며 Analysis SQL로 Record table을 수정하지 않는다.
Session provenance로 영향받은 Revision은 immutable 전체 단위로 정리하고 unaffected latest/null 선택은 primary 변경과 함께 반영한다.
private Revision/Analysis·lineage·ACK/control 참조가 있으면 제거/보존 근거를 명시하고 물리 FK/cascade 비용을 후속 검증한다.
대량 purge를 batch로 나누더라도 접근 차단은 유지하고 원 closure·locators·미완료 proof를 지우지 않는다. 필요한 참조를 잃는 root-first DELETE는 금지한다.

[Book의 RAW_OBJECTS·RAW_KEYS](../../../engineering/BOOK_DELETION_RAW_STORAGE.md)는 인계된 로컬
Core·Go 저장소의 고정 locator를 실제로 확인하고, 대상 wrapped DEK와 grant의 live DB 부재를
검증한다. [Book의 완료 판정](../../../engineering/BOOK_DELETION_COMPLETION.md)은
Run이 없는 Analysis·재처리 범위의 원 요청에서 여섯 체크포인트, 현재 claim, 양 모듈의 부재를 한 Tx에서 확인한다.
다른 범위의 Complete도 current claim·고정 checklist·각 모듈의 full coverage·미해결 external intent/dependency 부재를 함께 확인한다.
외부 I/O가 끝나기 전에 상태를 COMPLETED로 저장하거나 상태 전진만으로 proof를 생성하지 않는다.
체크포인트가 확정된 item은 재생성하지 않으며 필요 재확인은 같은 identity로 수행한다. 이미 완료된 요청의 새 capture로 대상 범위를 바꾸지 않는다.

## 실패·재시작·종료

| 상황 | 진행/정책 |
|---|---|
| 정상 PENDING/작업 없음 | 허용 due를 기록. 업무 실패 counter를 올리지 않음 |
| dependency 실패/부분 I/O 성공 | 검증된 item 증거는 가능한 bounded finish 단위로 보존하고 원 실패 분류/예산을 별도로 반영 |
| finish 응답 유실 | 원 plan/receipt·권위 fence로 effect 확인. 이미 삭제된 같은 자원은 idempotent 재확인 가능 |
| lease 상실/old Worker 응답 | 상태/CAS 저장 권한 없음. 새 claim에서 원 identity·실제 proof를 재검증 |
| late write/create·coverage 불명 | unresolved 유지·차단/경보. 새로운 정상 dispatch·가짜 absent/완료 금지 |
| budget/SLA 소진 | 원 요청 FAILED·safe partial failure·접근 차단/잔여 계획 유지. 새 remediation은 별도 |

늦은 job ID/effect 관측은 [WFP-P07](../workflow-persistence/deletion-execution-and-control.md)의 fresh control 담당자가
원 intent/coverage·현재 권한으로 검증해 수용한다. old claim으로 정상 상태를 변경하거나 관측을 버리고 absence를 확정하지 않는다.

claim/poll/HTTP retry·업무 실패·remediation attempt는 다른 counter다. 원 requestedAt/정책·SLA를 재시작/renew/parent 대기로 초기화하지 않는다.
Core의 batch 20/plan 10·5분 lease·고정 backoff 수치는 관측 source이며 Go 설정으로 복사 채택하지 않는다. live purge 24h 정본은 유지한다.
실행 정책·수치/예산·Retry-After와 상한은 후속 Worker/Port 설계 gate다. 구체 의미 없이 무한 retry/즉시 terminal 실패를 만들지 않는다.
종료는 새 claim 중단→유한 I/O·heartbeat 종료/join→pool Close다. join 실패를 lease 반환/프로세스 부재 증거로 처리하지 않는다.

## receipt key를 변경하는 단계의 잠금 보완

[receipt 전환/정리](../workflow-receipt-storage/transactions-and-retirement.md)에서는 parent/control-first 계획과 실제 key 변경 Tx를 분리한다.
기존 parent/Guard/control 잠금을 잡은 채 namespace key를 추가 선점하지 않는다. bounded key ref 계획을 commit한 뒤 fresh key-first Tx에서 현재 carrier/Guard/control을 공통 rank로 다시 검증한다.
namespace 예약의 incarnation·현재 claim/epoch/nonce·loaded version·control anchor revision을 함께 확인한다. 원 payload 제거/예약 전환/DB 항목 checkpoint는 동일 Tx다.
외부 정리는 exact intent commit 뒤 I/O와 fresh finish로 나누며 DB 제거만으로 외부 actual absence를 선언하지 않는다.
현재 삭제 control이 미완료/FAILED이면 차단 만료를 허용하지 않는다. [복원/해제](../workflow-receipt-storage/restore-and-key-release.md)의 authoritative clock/ABA 검증을 따른다.
missing 예약·CAS0·UNKNOWN은 원 효과 receipt/권위 DB를 확인하며 자동 신규 claim/작업 완료로 바꾸지 않는다. 전체 graph/실제 경합은 미실행 gate다.
