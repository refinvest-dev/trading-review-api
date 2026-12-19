# Workflow 삭제 저장·Tx·checkpoint 설계

상태: **구현 전 기술 검토안**. WUC-01~04를 저장 경계로 구체화하며 업무 코드·SQL/DDL·Worker 구현은 추가하지 않는다.
제품 의미는 Context, 실제 업무 상태는 TradingRecord/Analysis가 소유한다. Workflow 자체 Aggregate/상태 테이블/engine은 없다.
[Workflow Domain/Use Case](../workflow/README.md)·[Analysis 통합 판정](../analysis-decisions.md)·
[Context 후보 연결](../workflow-contract-review.md)을 입력으로 한다. ADR-079 전체와 일반화된 삭제 control 후보는 미채택이다.

Book DELETE는 [ADR-094의 Go 구현 경계](book-admission.md)에서 접수·동일 키 복구·공통 잠금의 적용 순서를 정한다.
Account DELETE는 [ADR-096 적용 설계](account-admission-and-coverage.md)에서 접수·하위 Book 정리·완료 경계를 정한다.
Raw-only DELETE는 [접수와 저장](raw-artifact-admission.md)·[Worker와 실제 부재](raw-artifact-execution.md)에서
ADR-098의 대상별 차단, 원 키 복구, 겹치는 삭제의 증거와 수용 순서를 정한다.
Book·Account 같은 상위 삭제가 Raw-only를 기다리는 연결은 [상위 의존성 설계](raw-artifact-parent-dependency.md)에서 정한다.
ImportSession DELETE는 [접수와 저장](import-session-admission.md)·[실행과 겹치는 삭제](import-session-execution.md)에서
ADR-100의 잠금·정리 범위, Raw-only 대기와 Book·Account 삭제의 위임을 정한다.
접수와 상위 접수의 위임은 [격리 구현](../../../engineering/IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)이고,
[상위 실행의 위임 대조](../../../engineering/IMPORT_SESSION_DELETION_PARENT_VERIFICATION.md)와
기본 꺼진 [Session Worker 모드](../../../engineering/IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)까지 반영했다. Session 접수의 HTTP·Main 연결은 없다.

## 읽는 순서

| 문서 | 범위 |
|---|---|
| [접수·inventory](admission-and-inventory.md) | WUC-01/02·일곱 count/closure/workset·원 receipt·snapshot/조회 |
| [Tx·잠금](transactions-and-locks.md) | 실제 Tx binding·공통 graph의 삭제 확장 후보·writer 참여·CAS/UNKNOWN |
| [실행·checkpoint](execution-and-checkpoints.md) | WUC-03·claim/plan/I/O/finish·component 증거·실패·종료 |
| [control·remediation](control-and-remediation.md) | WUC-04·Root 이후·중첩 coverage·공유 자원·인계/수명 |
| [source·수용 연결](review-and-acceptance.md) | DSD-R01~12·기존 Acceptance/계획·잔여 gate |
| [engineering 기록](../../../engineering/WORKFLOW_DELETION_STORAGE_REVIEW.md) | 기준 SHA·실제 확인과 미실행 범위 |

## 소유권과 소비 능력

| 소유자 | 자기 저장/소비 책임 | 금지 |
|---|---|---|
| TradingRecord | DeletionRequest·Guard/generation/tombstone·원 mapping·count/closure/checklist·control 관계·Record purge/진행·최종 decision | Analysis 내부 row/Repository 직접 접근 |
| Analysis | 영향 Run/result/private stage inventory·차단/cleanup intent·자기 purge/증거 checkpoint | 자기 cleanup 상태를 정상 접근 권위로 사용 |
| Workflow | 같은 Tx 참여·단계 순서·모듈 receipt 합성·전체 완료 조건 조율 | workflow.status/중복 진행 정본·모듈 table 직접 SQL |
| platform/bootstrap | Runner·같은 Scope binding·기술 clock/transport/log/종료 | 업무 scope/count/absence 의미 결정 |

Record의 child 영향 계획은 Analysis 공개 capability의 불변 summary/ref를 참조한다. Analysis Domain Root/SQL row를 복제하지 않는다.
공유 전체 진행은 Record DeletionRequest에 남고 Analysis는 자기 checkpoint만 소유한다. 물리 table 분리 자체가 Aggregate 추가는 아니다.

| 소비 능력 후보 | 입력/반환과 원자 범위 |
|---|---|
| DeletionReader | owner-filtered status·원 count/provenance·허용 progress/failure View. Root ACTIVE 불필요 |
| DeletionStore.LoadByID | command용 bounded Snapshot→Restore·현재 control/expected version. 읽기여도 Store 책임 |
| admission 참여 | 원 command identity·현재 Guard·고정 inventory receipt → 요청/차단/count/checklist/intent/mapping의 원자 receipt |
| plan/checkpoint/finish 참여 | 원 request·claim/plan ref·검증 결과 → 항목 증거/모듈 진행/전체 decision의 조건부 원자 receipt |
| remediation 참여 | 정확 FAILED·운영 actor·기존 coverage → 새 요청/원본 관계·계획 연결, 원 FAILED 보존 |

이는 생성할 interface/package 목록이 아니다. 필요한 작은 소비자 인터페이스/함수만 주입하며 같은 계약은 직접 연결한다.
Reader는 불변 View, command Load는 Store다. 일반 Update는 작은 비terminal metadata에 한정한다.
Admit·RecordAbsence/Advance·Complete·Fail·Remediate의 관련 변경을 일반 Update/Save/upsert로 우회하지 않는다.
함수 서명·typed receipt/error·물리 제약/SQL 상세는 후속 Port/SQL 검토에서 확정한다.

## 저장 모델의 경계

| 묶음 | 고정/갱신 의미 |
|---|---|
| 원 요청 | owner/target/scope·generation·operation/key/원 request 의미·requestedAt/revokedAt·실행 정책 pin. replay에서 새 값으로 resolve하지 않음 |
| 요청 시 count/checklist | 일곱 count·snapshot provenance·필수 component와 정의 의미. remediation/배포 뒤 current 규칙으로 재생성 금지 |
| 논리 closure | owner/불변 parent·영향 Revision/Run·기존 child/cleanup 관계·복구 가능한 참조. 고정 범위이며 상세 식별자 보완과 구분 |
| 실행 항목 | 원 closure에 속한 resource/incarnation·Run/attempt·외부 효과 identity·evidence·현재 plan ref. 새로운 정상 업무 대상 추가 아님 |
| 진행 | nonterminal 단계·component/item 상태·version·claim epoch/nonce/lease·nextDue·독립 실패 budget·safe failure |

Domain은 private fields·New/Restore/private validate·전이·복사 Snapshot 규약을 따른다. DB/Storage를 조회해 absence를 계산하지 않는다.
New ID는 Application의 Snowflake 능력으로 업무 Tx 밖에서 준비한다. legacy UUID/원 ID·wire/token/hash는 보존한다.
Root에 전체 object/record/evidence 목록을 적재하지 않고 bounded ref/count/receipt를 둔다. zero/NULL·저장 손상·typed nil을 성공으로 숨기지 않는다.

## 상태와 후속 조건

기존 REQUESTED→CANCELLING_JOBS→PURGING_PRIMARY→PURGING_OBJECTS→COMPLETED와 nonterminal→FAILED를 유지한다.
실행 item/checkpoint는 내부 상세이며 public 상태/새 endpoint를 추가하지 않는다. component 증거가 상태 전이를 정당화하고, 상태 자체는 증거가 아니다.
Raw-only는 retained Ledger/Analysis를 보존한다. Normalization ABSENT와 Analytics 미확인 계약을 동일 처리하지 않는다.
후속 [재처리 저장/Tx·실행 단계](../workflow-reprocessing-storage/README.md)에 parent/child·private 공개/실패·
수명과 ReprocessingRun/control rank 확장 후보를 연결했다.
[Workflow Port/SQL](../workflow-persistence/README.md)·[통합 판정](../workflow-decisions.md)에
소비자 메서드/receipt·조건부 저장·기존 계획과 제품/증적 gate를 연결했다. 다음은 Workflow HTTP/DTO 후보/잔여 결정 리뷰다.
문서/CI 완료는 업무 구현 전환이 아니다.

## ADR-081 receipt 삭제·최소 차단 연결

[receipt 저장 상세](../workflow-receipt-storage/README.md)는 채택된 Book/P30D/control+P180D 수명을 전제로 한다.
삭제 접수의 짧은 Tx에서 모든 receipt key를 잠그지 않는다. 기존 예약과 원 scope/current control이 즉시 차단을 유지하고 bounded Worker가 무공백 전환한다.
원장/진단은 기존 삭제 SLA·실제 부재에 따라 purge하며 최소 차단은 별도 허용 control 자료다. 차단 만료를 기다려 삭제를 완료하는 순환 의존을 만들지 않는다.
Raw-only retained 원장과 No-Run의 Run count 제외를 유지한다. Workflow 자체 Aggregate/engine·새 SQL/DDL은 추가하지 않았다.
