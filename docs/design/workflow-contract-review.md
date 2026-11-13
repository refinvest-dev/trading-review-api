# Workflow Context 계약 후보 연결

상태: **ADR-079·WP01~04 DRAFT 미채택**. [Context PR](https://github.com/refinvest-dev/context/pull/64), 고정 commit `c5e0ba6ac3a8b1c6c0eed204a009383cc3fe8c3b` 기준이다.
기존 [Workflow Domain/Use Case](workflow/README.md)·WFR-R01~12·WF-G01~08을 이어 구체화한다.
현재 public/Compute wire·hash/vector·상태/ACK와 업무 코드/DDL은 유지한다. merge/CI는 채택·구현 전환이 아니다.

## 제품 후보와 Go 책임

| 정본 후보 | 검토할 의미 |
|---|---|
| [접수·산출물](https://github.com/refinvest-dev/context/blob/c5e0ba6ac3a8b1c6c0eed204a009383cc3fe8c3b/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_DRAFT.md) | WP01 명시 outputs/full binding, WP02 동기 오류와 durable FAILED/receipt |
| [identity·child](https://github.com/refinvest-dev/context/blob/c5e0ba6ac3a8b1c6c0eed204a009383cc3fe8c3b/docs/TRADING_REVIEW_REPROCESSING_IDENTITY_DRAFT.md) | WP03 원 receipt replay·명시 retry, WP04 accepted Session 보존·별도 child profile |
| [consumer·수용·전파](https://github.com/refinvest-dev/context/blob/c5e0ba6ac3a8b1c6c0eed204a009383cc3fe8c3b/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_ACCEPTANCE_DRAFT.md) | WR-G01~08·고정 source/현재 차이·14개 미실행 assertion·활성화/중단 |
| [ADR-079](https://github.com/refinvest-dev/context/blob/c5e0ba6ac3a8b1c6c0eed204a009383cc3fe8c3b/docs/DECISIONS.md#adr-079--trading-review-workflow-reprocessing-contract-candidate-draft) | 미채택 상태·별도 정책/물리/운영 조건 |

Context는 제품 의미·정확 schema/hash/version·consumer/adoption, Go는 Domain·C/Q/Result·작은 소비자 capability·
Tx/Store/Reader·물리 모델과 실제 수용을 소유한다. WP 번호는 Go Aggregate/API operation이 아니다.
Workflow는 자체 Aggregate/진행 상태/table/engine을 추가하지 않고 Record/Analysis의 상태·checkpoint만 조율한다.

| 후보 | 우선안과 비용 | Go gate/후속 검토 |
|---|---|---|
| WP01 | 명시 outputs를 pin. 기존 logical hash는 유지하고 source/output/publish 차이는 full binding conflict; 유효한 다른 조합도 막힐 수 있음 | WF-G01/04: 새 selector/schema·legacy default·identity version 여부·Ledger-only latest |
| WP02 | 접근 가능한 source의 business 실패는 FAILED+410/422 receipt 원자 기록. 원 API의 동기 오류와 Then을 함께 보존 | WF-G01/07: 오류→실패 Run 연결 schema·현재 접근/identity·AdmissionRejected 경계 |
| WP03 | 같은 public key는 원 receipt/Run. 명시 retry는 새 key+실패 parent·같은 logical key·새 Run/attempt | WF-G01: request schema·retryable/remote fence·단일 successor·retention/복구 |
| WP04 | accepted Session과 child 실행 권위를 분리한 별도 binding/profile | WF-G02/03: type별 Compute·namespace/unique·private ID/FK·prepared read/grant |

ownerId/ownerScope exact bytes·nullable projection·원 target/config hash는 미확정이다. 새 hash field/default를 Go에서
만들지 않는다. reason/trigger/시각/attempt는 ADR-062 logical identity 밖이다. 기존 ID/Compute token/hash는 보존하고
신규 Go Aggregate ID만 Snowflake를 사용한다. public key·logical key·child/create/grant/ACK identity를 분리한다.

## WUC 경계에 미치는 후보 영향

### WUC-05 — RequestReprocessing

Command는 인증된 actor/current authority·Book/source·exact target/config·원 request key와 요청 의도를 받는다.
향후 outputs·명시 retry parent 입력은 Context schema 채택 뒤 DTO mapper가 별도 C로 변환한다.
HTTP DTO를 Domain/Store에 전달하거나 body owner를 권한 증거로 쓰지 않는다.

짧은 Workflow 소유 Tx에서 request namespace fence·공통 carrier/parent·현재 Guard 뒤 semantic equality와 logical claim을
검사한다. 일반 Update는 Admission을 대체하지 않는다. Record Store는 command Load/실패 Run/접수를 담당한다.
각 모듈의 작은 capability는 ADR-0001에 따라 같은 실제 PostgreSQL Tx에 bind하고 외부 I/O는 Tx 밖이다.

WP02 우선안에서 business admission 실패는 Run/실패 decision·request mapping·원 오류 receipt를 **Dispatch 없이**
원자 저장한다. 정상 접수는 Run/Dispatch/mapping을 원자 저장한다. malformed/foreign/현재 접근 거절에 새 Run을 만들지 않는다.
Use Case Result/오류는 admission rejection과 접수 후 terminal 실패를 구분하고 HTTP status/header는 mapper가 소유한다.
현재 410/422를 새 202로 바꾸거나 원 202를 terminal FAILED 때문에 422로 재응답하지 않는다.
Run을 가리키는 public 오류 필드/header는 미채택이며 Go에서 추측 구현하지 않는다.

WP03 retry parent는 같은 full binding의 정확 FAILED Run이고 active/success·이전 dispatch/create/발행 fence를 재확인한다.
동시 retry는 하나의 successor로 수렴하며 원 public key mapping은 최초 Run에 남는다. FAILED는 Compute 종료 proof가 아니다.
UNKNOWN이나 CANCELLED를 FAILED retry로 바꾸지 않는다. 원 Run을 재개하거나 worker counter를 reprocessing attempt로 쓰지 않는다.

### WUC-09/10 — private Record/Analysis 준비

Record의 child intent는 parent Run/attempt·child role/ID·원 source Session/Revision/provenance·target/input/result pin을
고정한다. Session ACCEPTED/createdRevision·ordinary validation claim은 바꾸지 않는다.
Core V3의 active-session unique와 VALIDATING 기반 worker/publication은 ordinary Import 구현 근거이며,
Compute가 같은 Session unique를 갖는다는 뜻이 아니다. namespace/constraint는 Go 저장 설계에서 별도 검증한다.

Compute raw normalization과 canonical rebuild/reconstruction·Finding-only는 서로 다른 지원 조건이다.
현재 Finding disabled literal·raw 기반 normalization만으로 새 surface가 구현됐다고 하지 않는다.
purpose를 strict 기존 DTO에 임의 추가하거나 일반 validation/AUC-01로 private child를 우회 접수하지 않는다.
원 create key/body/token·grant CAS/최초 receipt를 BindOnce하고 create/grant UNKNOWN은 원 effect로 조정한다.

private R2는 AnalysisInputIdentity에 쓸 stable Revision ID·sealed stage incarnation·검증 receipt에 결속한다.
prepared-source capability는 Record 공개 contract이며 목적 제한·현재 Guard·bounded read/export·grant를 확인한다.
일반 published Reader에 includeStaging flag를 추가하거나 caller가 만든 DTO를 접근 proof로 쓰지 않는다.
V2 supplement/manifest·input bytes/hash closure·FK/namespace·최종 Tx materialization 비용은 WF-G03의 열린 조건이다.

### WUC-11/12 — final publication·failure

Workflow가 final Tx를 소유하고 Record/Analysis는 같은 실제 scope에 참여한다. exact source/target/outputs·parent/child attempt·
현재 Guard/claim epoch/row version·stage incarnation/hash를 검증한다. 두 child·lineage·Book pair(요청 시)·
Reprocessing COMPLETED/logical success·disposition/각 ACK Outbox가 함께 commit돼야 한다.
모듈 호출 순서만으로 모든 writer의 잠금 순서를 증명하지 않는다. 일반 Update로 원자 publication/failure를 우회하지 않는다.

known-abort/실패·취소 선행 시 private cleanup 책임을 남기고 R1/A1을 보존한다. commit UNKNOWN은 원 receipt/두 child·
Run/pair/outbox로 조정하며 SELECT miss로 rollback·새 attempt·orphan cleanup을 확정하지 않는다.
ACK는 commit 뒤 원 key/body로 전송한다. prepare는 PERSISTED가 아니며 ACK 유실로 재발행하지 않는다.
일반 취소/실패는 새 stale ACK 사유가 아니다. ADR-073/private 수명·AP05·Analytics actual absence는 별도 미채택 조건이다.

## gate와 수용 상태

WF-G01/02는 **후보 작성/연결 완료, 미채택·미구현**이다. WR-G01/02/03의 exact schema/consumer·원 hash/vector·
retry/child 지원을 충족해야 닫힌다. WF-G03/04 private 저장/전체 graph·Ledger-only latest, WF-G05/06 수명/실제 purge/control,
WF-G07/08 ingress/authority·운영/명시 구현 전환도 열려 있다. 이번 후보는 삭제 request-time count/checklist·carrier를 대체하지 않는다.

기존 [수용 연결](workflow/review-and-acceptance.md)의 canonical TR-ACC·LUC/AND/AUC/AST/AWR/APC·RACK 계획을 유지한다.
Context WR-DRAFT-01~14는 output/실패 receipt·retry/child 차이를 확인할 **미실행 assertion**이다.
새 Go semantic ID 목록을 중복 생성하거나 기존 Core/E2E 성공을 Go Workflow 성공으로 승계하지 않는다.

실제 문서/source 검사와 미실행 범위는 [검토 기록](../../engineering/WORKFLOW_CONTRACT_REVIEW.md)을 따른다.
Context 후보 이후 snapshot/정확 revision·consumer를 전파하며 Go snapshot 체계 구축을 주장하지 않는다.
E2E는 integration sync 선행이다. 다음은 Workflow 저장/Tx·checkpoint/실행 단계·소비자 Port 상세 검토이며
채택·명시한 업무 구현 범위 전환 없이 새 Store/HTTP/Worker·migration을 만들지 않는다.


## HTTP/DTO 문서 후보 연결

[Workflow HTTP/DTO 리뷰](workflow-http-dto-review.md)에 기존 삭제 5개 profile 재사용·재처리 4개 registry/DTO·
outputs/retry parent/기록 실패 Run 연결·원 receipt와 현재 trace·C/Q/Result/중계/권위의 후속 문서 후보를 연결했다.
새 OpenAPI/schema/HTTP 구현 증거는 아니며 WR/WF gate와 미채택 상태는 유지한다.
