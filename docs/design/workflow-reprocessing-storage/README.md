# Workflow 복합 재처리 저장·Tx·실행 단계

상태: **구현 전 기술 검토안**. WUC-05/08~12를 상세화하며 새 Go 업무 코드·SQL/DDL·Compute 계약 구현은 추가하지 않는다.
[Workflow Domain/Use Case](../workflow/README.md)·[WP01~04 연결](../workflow-contract-review.md)·
[삭제 저장 설계](../workflow-deletion-storage/README.md)가 입력이다. 제품 정본은 Context이고 ADR-079/073 등 DRAFT는 미채택이다.

## 문서와 소유권

| 문서 | 내용 |
|---|---|
| [접수·identity](admission-and-identities.md) | WUC-05·원 request/logical/full binding·WP02 실패 commit·WP03 retry |
| [child 준비](child-preparation.md) | WUC-09/10·type별 surface·독립 실행·BindOnce·private source/검증 receipt |
| [Tx·최종 공개](transactions-and-publication.md) | WUC-11·공통 graph 확장 후보·요청 산출물/lineage/pair/ACK 원자성 |
| [실패·취소·수명](failure-cancellation-and-lifecycle.md) | WUC-08/12·UNKNOWN·cleanup/control·ACK/만료·삭제/재시작 |
| [source·기존 수용 연결](review-and-acceptance.md) | RSD-R01~12·canonical/WR/RACK/Go 계획·남은 gate |
| [engineering 기록](../../../engineering/WORKFLOW_REPROCESSING_STORAGE_REVIEW.md) | 조사 SHA·실제 검사·미실행 |

Record는 ReprocessingRun·source/target/의도·logical active/success·Record child·Book pair·parent 진행의 정본이다.
Analysis는 A2 Run/입력·stage/result·준비/cleanup checkpoint와 자기 ACK를 소유한다. Workflow는 같은 Tx/단계와 공개 결정을 조율한다.
별도 workflow.status/table/engine·복제된 Aggregate·Record→Analysis import를 추가하지 않는다.
교차 능력은 공개 contract/불변 DTO이며 module.go가 내부를 조립한다. bootstrap은 같은 실제 Tx-bound Scope만 연결한다.

| 소비 능력 후보 | 저장 경계 |
|---|---|
| Record ReprocessingReader/Store | 순수 상태/목록 View와 command LoadByID→Restore를 분리. bounded Root만 로드 |
| admission | 원 Guard/request/logical 판정·Run/Dispatch/mapping 또는 WP02 후보의 실패 decision/receipt |
| child intent/prepared source | 원 parent/attempt·child 목적/ID·immutable source/input/policy·stage incarnation·제한된 export/grant |
| Analysis prepared child | 전용 private 접수·입력 pair BindOnce·sealed/verified stage·불변 준비 receipt |
| final publication | requested outputs·lineage/difference·pair·parent/child 완료·logical success·모듈별 disposition/ACK |
| cancellation/failure/control | 원 terminal decision·active 실행 차단·cleanup/effect 보존·모듈별 actual-absence checkpoint |

실제 소비자별 작은 인터페이스/함수를 사용한다. 이 표를 그대로 모든 interface/package/공통 Repository로 만들지 않는다.
공개 모듈 경계에 Aggregate·SQL row·pgx.Tx·기술 Scope·HTTP DTO를 노출하지 않는다. C/Q/Result와 API req/res도 분리한다.
일반 Update는 작은 비terminal 진행에 한정하고 Admission/ChildBind/Cancel/FinishFailure/Publication을 대체하지 못한다.

## 영속 모델의 최소 묶음

| 묶음 | 고정/변경 의미 |
|---|---|
| parent Run | owner/Book·exact source/target/config·type/outputs/publish 의도·원 정책/시각·public/logical 관계. bounded 전이/phase ref만 변경 |
| child intent | parent Run/업무 attempt·child 역할/목적·원 source/provenance·child ID·입력/결과 pair·cleanup 소유권. once-only binding |
| Dispatch/effect | 단계별 원 create/grant body/key·attempt/token·receipt/current status·send fence·독립 lease/counter |
| private 준비 | stable R2 ID·source/input/hash·immutable stage incarnation·verification/준비 receipt·제한 접근/수명 |
| final decision | exact requested children/source/target/hash·lineage/difference·허용 pair·logical success·Outbox. commit 후 불변 |

New/Restore/private validate·복사 Snapshot과 typed ID 규칙을 따른다. mutable Root는 전체 records/Metric/evidence를 보유하지 않는다.
신규 Aggregate Snowflake는 업무 Tx 밖에서 발급해 원 intent에 고정하고 legacy ID·Compute token/hash는 보존한다.
Restore가 current registry/default·새 ID/event를 만들거나 미확인 lineage를 []/hash=0으로 채우지 않는다.

## 내부 단계와 공개 상태

```text
접수/고정 pin -> 입력 검증 -> 필요한 Record child 준비 -> 필요한 Analysis child 준비
 -> 요청 산출물 검증 -> 최종 단일 Tx 공개 -> 모듈별 ACK 전달/후속 정리
```

이는 내부 checkpoint 순서이며 새 public status enum이 아니다. 기존 parent PENDING/VALIDATING_INPUT/RUNNING/COMPLETED/FAILED/CANCELLED를 유지한다.
Ledger-only는 A2를 만들지 않고 Analysis-only는 R2를 만들지 않는다. outputs를 정하는 현재 wire 공백은 WP01에서 먼저 채택해야 한다.
WUC-06/07은 순수 조회이며 claim/입력 생성/latest 전환을 하지 않는다. private child ID/결과 링크를 public completed child로 노출하지 않는다.
후속 [Workflow Port/SQL](../workflow-persistence/README.md)·[통합 판정](../workflow-decisions.md)에
소비자 메서드/receipt·제약/전체 graph·기존 계획과 제품/증적 gate를 연결했다. 다음은 Workflow HTTP/DTO 후보/잔여 결정 리뷰다.
문서·기술 CI 성공을 업무 구현/제품 정책/운영 인계 완료로 해석하지 않는다.
