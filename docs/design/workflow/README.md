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
최신 [ADR-080 채택 정책](../workflow-policy-decisions.md)·[기록](../../../engineering/WORKFLOW_POLICY_ADOPTION_REVIEW.md)을 먼저 읽는다.
①~④ 원칙은 채택됐다. exact req/res·오류 code·receipt 수명/삭제/key 재사용·profile/legacy는 관련 업무 구현 전에 문서로 확정한다.
내부 물리 model/Port/함수는 확정 의미 안에서 상세 설계와 구현 검증으로 구체화하며 업무 구현/활성화는 별도다.


[Request/receipt·No-Run 상세 계약](../workflow-admission-contract.md)·[기록](../../../engineering/WORKFLOW_ADMISSION_CONTRACT_REVIEW.md)은
원 descriptor·source 분류/commit·admit422 전용 branch와 기존 RecordedFailure를 연결한다. 수명 수치는 선택 대기이며 새 업무 구현은 추가하지 않았다.


**2026-11-15 ADR-081 수명 확정**: [현재 정책 연결](../workflow-admission-contract.md)·[기록](../../../engineering/WORKFLOW_RECEIPT_RETENTION_REVIEW.md)이 과거 선택 대기보다 우선한다.
최소 원장 Book 수명·진단30일·삭제 후 최소 차단180일이며 명시 삭제·예약 공백 없는 전환·owner+operation key 차단을 따른다.
정책은 재승인하지 않는다. 새 SQL/TTL/cleanup·Store/HTTP/Worker를 구현한 것은 아니며 실제 저장/경합/삭제/복원 수용·운영 활성화는 별도다.

## ADR-081 후속 receipt 저장·Tx 설계

[receipt 저장 상세](../workflow-receipt-storage/README.md)·[검토 기록](../../../engineering/WORKFLOW_RECEIPT_STORAGE_REVIEW.md)에서
Record 소유 최소 원장/진단/차단·작은 Reader/Store 능력·key-first 예약 전환/해제·slot incarnation/claim/anchor CAS·bounded cleanup/restore를 읽는다.
채택된 Book 수명/P30D/control+P180D는 유지한다. 기존 namespace graph에 receipt mutation 참여를 보완했으며 parent 잠금 뒤 key를 추가하지 않는다.
기술 우선안/미실행 수용 계획이다. Context 정책/schema·업무 코드·SQL/DDL·cleanup·실제 경합/부재/복원·업무 구현 활성화를 추가한 것은 아니다.

## Receipt 필드·근거·key 보호 후속

[descriptor/decision](../workflow-receipt-storage/descriptor-and-decision.md)·[witness/진단](../workflow-receipt-storage/witness-and-diagnostics.md)에서
full request/Target/Config 경로·presence·원 decision·필수 근거 동수명과30일 진단 allowlist를 확인한다.
[key/control](../workflow-receipt-storage/key-and-control-protection.md)·[codec/legacy](../workflow-receipt-storage/legacy-and-codec.md)·[기록](../../../engineering/WORKFLOW_RECEIPT_FIELDS_REVIEW.md)은
최소 key 보호 표현/쓰기 차단 정비 회전·root 독립 control·nested extension/값 동등성·정확 상한/이관 gate를 구체화한다.
ADR-080/081의 namespace/보존 기간은 유지한다. 기술 권고/미실행 계획이며 Context/schema·crypto/SQL·업무 구현/활성화는 추가하지 않았다.

## Receipt 물리 관계·SQL 우선안

[계약 경계](../workflow-receipt-storage/contract-boundaries.md)·[물리 모델](../workflow-receipt-storage/physical-model.md)·[SQL/잠금](../workflow-receipt-storage/sql-and-lock-plan.md)에서
Context ADR-082 미채택 후보와 여섯 relation·FK/unique/index·profile SHARE→namespace advisory fence→slot/Guard/control·CAS/해제를 읽는다.
[수용 계획](../workflow-receipt-storage/physical-review-and-acceptance.md)·[기록](../../../engineering/WORKFLOW_RECEIPT_PHYSICAL_REVIEW.md)은 실제 FK/권한/이력·전체 writer/복원 gate를 구분한다.
현재 API/hash·ADR-080/081은 유지한다. 후보 수치/closed nested/시각 비교 채택·SQL 실행/DDL·업무 코드/운영 활성화는 수행하지 않았다.

## ADR-082 source 리뷰·기술 검증 범위

[채택 범위 리뷰](../workflow-request-profile-review.md)·[기록](../../../engineering/WORKFLOW_REQUEST_PROFILE_REVIEW.md)을 먼저 읽는다.
Config hash/DTO의 실제 표기 변화 때문에 기존 동일 instant 자동 동등화 권고를 수정했다. canonical 입력 표기 수정·구조 원칙 권고·정확 수치 보류를 구분하며 ADR-082는 아직 미채택이다.
[격리 SQL 계획](../workflow-receipt-storage/sql-verification-plan.md)은 향후 기술 실험 범위만 제안한다. 이번에는 source/fixture 기반 순수 함수·DTO 관측과 문서 작업만 수행했다.
새 SQL/DDL/업무 코드·정책 채택/운영 활성화는 없고 ADR-080/081·legacy hash/key·원 receipt를 유지한다.

## ADR-082 요청 예산·경계 검토

[예산 검토](../workflow-request-budget-review.md)·[기록](../../../engineering/WORKFLOW_REQUEST_BUDGET_REVIEW.md)을 읽는다.
200자/UTF8 bytes·map 개수·wire body/depth는 별도 조건이다. 기존 schema/synthetic JSON 측정은 실제 caller/HTTP/decoder 메모리·업무 수용이 아니다.
ADR-082 채택은 명시 결정 대기이며 정확 수치는 후보다. 새 업무/SQL·codec/runtime·운영 활성화 없이 ADR-080/081·legacy/hash/key를 유지한다.
