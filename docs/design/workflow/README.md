# Workflow 삭제·복합 재처리 상세 설계

상태: **구현 전 Domain/Use Case 검토안**. 새 Go 업무 코드·Store/HTTP/Worker·DDL을 추가하지 않는다.
제품 정본/후보 채택은 Context, Go 계층·조립·저장 설계는 이 저장소가 소유한다.
기존 [Analysis 통합 판정](../analysis-decisions.md)의 AT-T01~09와 AIR-R09를 입력으로 한다.

## 읽는 순서

| 문서 | 확인할 내용 |
|---|---|
| [상태와 Domain](domain-and-ownership.md) | Record DeletionRequest/ReprocessingRun·Analysis checkpoint, 순수 불변식·영속 원자 경계 |
| [삭제](deletion.md) | request-time count/checklist·Guard·actual absence·retry/재시작·Root 이후 control |
| [복합 재처리](reprocessing.md) | source/target·private R2→A2·최종 공개·취소/UNKNOWN·ACK/수명 |
| [Use Case·참여 capability](usecases.md) | WUC-01~12 C/Q/Result·Tx owner·오류·현재 public API와 내부 wire 공백 |
| [Context 계약 후보 연결](../workflow-contract-review.md) | WP01~04·outputs/실패 receipt/retry/child·WR gate·미채택 상태 |
| [source·수용·잔여 조건](review-and-acceptance.md) | WFR-R01~12·Context/기존 구현 차이·기존 계획 연결·WF-G01~08 |

Workflow는 **상위 Application**이다. 자체 Aggregate·독립 진행 상태·상태 테이블·Workflow Engine을 소유하지 않는다.
재개 판단은 Record가 소유한 요청/Run·Dispatch·receipt와 Analysis가 소유한 실행/준비/정리 checkpoint에서 얻는다.
두 모듈의 상태를 별도 workflow.status에 복사하거나 모듈 table에 직접 SQL을 실행하지 않는다.

독립 Go API/Worker·내부 tradingrecord+analysis·Python Compute 계산·기존 PostgreSQL의 TR 소유권 인계·
Core TR writer 중단·초기 Core→Go/향후 Gateway HTTP/JSON은 유지한다. 이중 쓰기 운영을 추가하지 않는다.
Record Guard/Generation/Tombstone가 최종 권위며 Analysis는 Record 공개 contract만 소비한다. Record는 Analysis를 import하지 않는다.

## 이번 산출물의 의미

- 기존 결정: Raw-only 보존, R2/A2 비공개 준비·단일 Tx 공개, disposition/ACK Outbox 원자성, 외부 I/O는 Tx 밖.
- Go 기술 우선안: 작은 Tx-bound 참여 능력, exact immutable receipt와 checkpoint, Account 범위 control carrier 재사용 검토.
- 미채택/증적 대기: AP01~06/ADR-078·ADR-073·삭제 control DRAFT, child identity/출력 선택·private source 물리 모델,
  Analytics actual absence·최종 pointer 경합·authority와 실제 인계. 문서 merge·CI 성공은 이를 닫지 않는다.

고정 source와 실제 검사/미실행 구분은 [리뷰](review-and-acceptance.md)를 따른다.
이 문서는 후속 Workflow 저장/Tx·Worker·Port/SQL 설계의 입력이며 해당 구현/수용을 완료했다고 주장하지 않는다.


## 후속 삭제 저장 상세화

[삭제 저장/Tx·checkpoint](../workflow-deletion-storage/README.md)에 WUC-01~04의 모듈별 저장 능력·count/closure/workset·
접수/완료 원자성·control rank 후보·component proof·Root 이후/overlap/remediation과 source 12건을 연결했다.
새 SQL/실행 증거는 아니다. 후속 [재처리 저장/Tx·실행 단계](../workflow-reprocessing-storage/README.md)에
WUC-05/08~12·child/private source·원자 공개/실패·UNKNOWN/수명을 상세화했다.
[Workflow Port/SQL](../workflow-persistence/README.md)·[통합 판정](../workflow-decisions.md)에
WFP-P01~19·WT-T01~08·기존 수용/제품/증적 gate를 연결했다.
[Workflow HTTP/DTO 후보](../workflow-http-dto-review.md)에 기존 삭제 profile·새 재처리 후보와 C/Q/Result·원 receipt/authority를 연결했다.
후속 [OpenAPI 후보 연결](../workflow-openapi-review.md)에 Context public/internal 8개 operation·정적 schema/예제/변이를 연결했다.
후속 [consumer 통합 판정](../workflow-consumer-review.md)은 실제 source·legacy/receipt·불명 pin·Web 중계/child projection과 잔여 gate를 연결한다.
후속 [① identity/hash 논의](../workflow-identity-policy-review.md)는 검증 owner·신규 표현·legacy 보존의 미채택 후보를 연결한다.
② binding·③ receipt·④ source pin은 뒤 논의이며 정책 채택/업무 구현 전환은 별도다.


후속 [② request/execution binding](../workflow-binding-policy-review.md)은 same-key의 원 요청 의미와 cross-key의 실행 수렴을 나누고,
reason audit·명시 retry parent/chain·현재 Guard/Tx·① Config/legacy 권고 범위를 연결한다. ①/②는 계속 미채택이다.
후속은 정확 채택 범위 확인과 ③ 원 admission receipt·④ source pin 논의다. hash/schema·업무 구현 전환이 아니다.


후속 [③ 원 admission receipt](../workflow-receipt-policy-review.md)·[기록](../../../engineering/WORKFLOW_RECEIPT_POLICY_REVIEW.md)은
원202/현재FAILED·기록410/422·요청별 audit/수렴·현재 trace/Guard·UNKNOWN/TTL/삭제를 구분한다.
①~③은 미채택이며 다음은 정확 채택 범위 확인과 ④ 불명 source pin 논의다. 새 schema/hash/업무 구현은 추가하지 않는다.


후속 [④ source pin](../workflow-source-pin-policy-review.md)·[기록](../../../engineering/WORKFLOW_SOURCE_PIN_POLICY_REVIEW.md)은
정상 legacy 부족의 지원 source 제한·versioned No-Run 거절과 기술 오류/원 receipt UNKNOWN·현재 Guard/Tx·수명/삭제를 구분한다.
①~④는 미채택이다. 후속은 통합 결정표와 필요한 variant/consumer·수명/운영 수용/전파 계획이며 업무 구현 전환은 별도다.
