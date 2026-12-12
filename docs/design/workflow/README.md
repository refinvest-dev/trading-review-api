# Workflow 삭제·복합 재처리 상세 설계

현재 정책/미결 조건은 [설계 준비도](../../../engineering/DESIGN_READINESS.md), 전체 자료 선택은 [업무 지도](../README.md)를 따른다.
아래 Domain/모듈 책임은 유지하며, 후속 저장/HTTP/receipt 자료의 작성 경과와 실제 구현/정책 채택을 구분한다.

상태: **구현 전 Domain/Use Case 검토안**. 새 Go 업무 코드·Store/HTTP/Worker·DDL을 추가하지 않는다.
제품 정본/후보 채택은 Context, Go 계층·조립·저장 설계는 이 저장소가 소유한다.
기존 [Analysis 통합 판정](../analysis-decisions.md)의 AT-T01~09와 AIR-R09를 입력으로 한다.

## 읽는 순서

| 문서 | 확인할 내용 |
|---|---|
| [상태와 Domain](domain-and-ownership.md) | Record DeletionRequest/ReprocessingRun·Analysis checkpoint, 순수 불변식·영속 원자 경계 |
| [삭제](deletion.md) | request-time count/checklist·Guard·actual absence·retry/재시작·Root 이후 control |
| [Account 삭제 접수와 정리 권한](../workflow-deletion-storage/account-admission-and-coverage.md) | ADR-096·하위 Book 의존성·Account 전체 완료와 PostgreSQL 검증 순서 |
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
- 채택 범위 외의 미결/증적 대기: AP01~06/ADR-078·ADR-073·삭제 control DRAFT, child 상세/정확 출력 wire·private source 물리 모델,
  Analytics actual absence·최종 pointer 경합·authority와 실제 인계. 문서 merge·CI 성공은 이를 닫지 않는다.

고정 source와 실제 검사/미실행 구분은 [리뷰](review-and-acceptance.md)를 따른다.
이 문서는 후속 Workflow 저장/Tx·Worker·Port/SQL 설계의 입력이며 해당 구현/수용을 완료했다고 주장하지 않는다.


## 후속 삭제 저장 상세화

[삭제 저장](../workflow-deletion-storage/README.md)·[재처리 저장](../workflow-reprocessing-storage/README.md)·[Port/SQL](../workflow-persistence/README.md)·[통합 판정](../workflow-decisions.md)에 상세 자료가 있다.
정책/HTTP/receipt 후속은 [업무 지도](../README.md)의 Workflow/receipt 행에서 선택한다. 현재 잔여 조건은 [WF-G01~08](review-and-acceptance.md)에 연결한다.

## ADR-081 후속 receipt 저장·Tx 설계

[receipt 저장 지도](../workflow-receipt-storage/README.md)와 [현재 준비도](../../../engineering/DESIGN_READINESS.md)를 따른다. 정책 확정과 실제 cleanup/부재/복원 수용은 별개다.

## Receipt 필드·근거·key 보호 후속

[receipt 저장 지도](../workflow-receipt-storage/README.md)의 필드/witness/key/codec 자료를 선택한다. 새 보안/업무 구현 완료를 뜻하지 않는다.

## Receipt 물리 관계·SQL 우선안

[물리 후보/SQL 자료](../workflow-receipt-storage/README.md)와 [기술 검증 조건](../../../engineering/DESIGN_READINESS.md)을 따른다. 문서 SQL은 미실행이다.

## ADR-082 source 리뷰·기술 검증 범위

[ADR-082 적용 지도](../workflow-request-profile.md)를 따른다. 신규 입력 원칙·상한·encoding/오류 정책은 채택됐으며 과거 미채택 기록으로 재승인하지 않는다.
정확 wire/consumer·실제 수용은 남아 있고 [격리 SQL 계획](../workflow-receipt-storage/sql-verification-plan.md)도 미실행이다. 정책 채택은 새 업무/SQL 구현 승인이나 운영 활성화가 아니다.

## ADR-082 요청 예산·경계 검토

[요청 예산 검토](../workflow-request-budget-review.md)를 따른다. 문자/byte/개수/depth 측정은 실제 HTTP/메모리·업무 수용이 아니다.
