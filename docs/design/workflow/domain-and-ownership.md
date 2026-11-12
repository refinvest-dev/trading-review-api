# Workflow가 조율하는 상태와 Domain

상태: [상세 설계 검토안](README.md). 아래 필드/행위 이름은 설계용이며 새 Go 타입·column·wire 선언이 아니다.
제품 기준은 Context ADR-061/062/063/072와 lifecycle/versioning/persistence다.

## 모듈별 소유권

| 소유자 | 보존하는 사실 | 제공/소비 경계 |
|---|---|---|
| TradingRecord | Account/Book/Session/Artifact·Ledger, 현재 scope 차단/세대·Tombstone, DeletionRequest, ReprocessingRun, Book latest pair | 자기 Domain/Store·공개 Guard/Control·prepared source·publication 능력 |
| Analysis | AnalysisRun/Result·input binding·private A2 stage·실행 차단/cleanup checkpoint·자기 Dispatch/ACK | Record 공개 계약을 소비하고 자기 검증/준비/공개/정리 receipt 제공 |
| Workflow Application | 작업 순서·교차 오류 전파·같은 Tx의 참여자 호출 | 상태는 위 모듈에 저장. 자체 Root/진행 저장소·Record/Analysis table 직접 접근 없음 |
| Python Compute | normalization/reconstruction/analytics 계산·job/attempt/terminal payload·제한 수명 runtime | 기존 HTTP로 제출/poll/result/ACK·유효한 runtime 삭제 계약 |
| bootstrap/platform | 동일 실제 Tx binding·pool/transport·기술 수명 | 업무 Guard/세대·출력 선택·재시도 정책의 정본 아님 |

DeletionRequest와 ReprocessingRun은 **Record 소유 Aggregate**다. Analysis checkpoint는 해당 작업 참여 사실이며
삭제 접근 허가나 재처리 전체 성공의 별도 권위가 아니다. private 준비는 모듈 소유 checkpoint로 허용하지만 공개 성공은 함께 확정한다.
모듈 간에는 불변 DTO/receipt·typed 업무 오류만 전달한다. Domain Root·pgx.Tx·persistence row·HTTP DTO를 노출하지 않는다.

## DeletionRequest 카드

| 분류 | 내용·불변식 |
|---|---|
| identity | 신규 typed Snowflake ID, owner·targetType/opaque targetID·requestedScope, 해당 scope의 deletionGeneration |
| 불변 접수 사실 | requestedAt/revokedAt·일곱 count와 snapshot provenance·고정 required checklist·논리 cleanup 범위/불변 parent 관계 |
| 변경 가능한 진행 | 상태·현재 미완료 component/item checkpoint·failure/attempt·시각·expected row version. 실행 lease와 업무 실패 counter는 별개 |
| 민감한 정리 정보 | 필요한 opaque object/resource locator는 접근 제한된 모듈 저장. public Result·log/audit payload에 노출하지 않음 |
| terminal | COMPLETED는 모든 필수 live component 실제 부재. FAILED는 원 attempt 종료·차단 유지, 새 remediation으로 복구 |
| 수명 | 원본/remediation/control 관계와 최소 payload-free audit. live 완료와 rolling backup due를 구분하며 무기한 식별자 보존을 새로 허용하지 않음 |

```text
REQUESTED → CANCELLING_JOBS → PURGING_PRIMARY → PURGING_OBJECTS → COMPLETED
각 non-terminal 단계 → FAILED
```

순수 행위 후보는 NewRequest/Restore·Start·BeginPrimaryPurge·BeginObjectPurge·RecordComponentAbsence·Complete·Fail이다.
공통 BaseAggregate나 모든 전이에 이벤트 큐를 강제하지 않는다. New에는 명시 ID/시각/검증된 scope 값이 들어가며 I/O가 없다.
Restore는 저장한 count·세대·원 FAILED 이력·checkpoint를 보존하고 현재 live row로 재집계하거나 purge를 재실행하지 않는다.
전이는 단조로운 단계/증거·허용 component·시각/terminal 조건을 검사한다. 상태만 전진시켜 완료하거나 count=0으로 증거를 대신하지 않는다.

checklist의 의미는 접수 시 고정한다. checklist version을 저장할지는 물리 설계에서 결정하지만 배포 후 최신 규칙으로 과거 요청의
필수 component를 줄이지 않는다. 기존 Core가 scope별 checklist를 재구성하는 방식은 [source 차이](review-and-acceptance.md)로 남긴다.
실제 외부 부재·현재 owner/parent·lease/세대·CAS는 Domain이 DB/Storage를 조회해 판단하지 않는다.
Application/전용 저장 능력이 검증한 component별 증거를 정확 요청에 결속한다.

자동 retry는 같은 요청의 미완료 항목만 진행한다. FAILED를 REQUESTED로 되돌리지 않는다. operator remediation은 새 ID,
원 scope/generation·revokedAt·count/provenance·잔여 coverage를 연결한다. 원 요청의 FAILED와 감사 이력은 그대로다.
public retryable이 새 remediation 가능성을 뜻해도 원 terminal attempt를 다시 연다는 의미가 아니다.

## ReprocessingRun 카드

| 분류 | 내용·불변식 |
|---|---|
| identity/source | 신규 typed Snowflake ID·owner/Book·exact source Revision/optional source Analysis·source hashes/VersionSet·DAG parent |
| target/의도 | type·exact target VersionSet·필요 AnalysisConfig/hash·reason/trigger/actor·inputAvailability·publish 의도·요청 출력 범위 |
| 멱등성 | public request mapping과 ADR-062 logical key를 분리. 한 logical key의 active attempt 하나·성공 output 하나 |
| 진행 | PENDING/VALIDATING_INPUT/RUNNING·child 실행/준비 참조·attempt/retryOf·현재 scope proof·expected version |
| 완료 | requested child IDs·difference summary/lineage·terminal 상태/시각은 최종 공개 decision에 결속 |

```text
PENDING → VALIDATING_INPUT → RUNNING → COMPLETED
완료 전 → FAILED / CANCELLED
```

terminal Run은 재개하지 않는다. 동일 실패의 조회/replay와 승인된 새 explicit retry를 구분하며, 후자는 새 Run/증가 attempt·retryOf를 가진다.
원 Reprocessing attempt, child Run, Go claim epoch/nonce, row version, Compute attempt/token·grant revision은 서로 다르다.
Go 재claim/HTTP 재전송으로 업무 attempt나 Compute attempt를 올리거나 예산/시각을 초기화하지 않는다.

New/Restore·StartValidation·StartExecution·RecordPreparedChild·CancelBeforePublication·FinishFailure·CompletePublication이 행위 후보다.
준비 ref는 bounded metadata이며 전체 canonical/Metric/evidence를 Root 안에 적재하지 않는다. difference summary도
정본의 count/status/version 변화 설명이지 Go가 Python 계산을 재구현하거나 Finding 인과를 생성하는 경로가 아니다.
Domain의 Complete 호출만으로 결과·logical success·Book pointer·ACK가 저장되는 것은 아니다.

## 순수 모델과 원자 저장의 경계

command용 LoadByID는 Store, 순수 Query는 Reader다. 일반 Update는 작은 비terminal 진행 변경에 한정한다.
Deletion Admission/RecordComponentAbsence+진행/Complete·Reprocessing Admission/child BindOnce/FinishFailure/Cancel/Publication은
관련 intent·mapping·claim·checkpoint·후속 cleanup·ACK를 함께 바꾸는 **전용 원자 능력**이다.
범용 Save/upsert로 이 경계를 우회하지 않는다. 정확 메서드/SQL은 후속 저장 설계에서 소비자별로 정한다.

mutable Root는 private fields·New/Restore/private validate·전이/저장 검증·복사 snapshot 규약을 따른다.
zero value/참조 alias·손상된 Restore를 정상 입력으로 수용하지 않는다. getter는 값/필요 깊이의 copy만 반환한다.
신규 ID 발급은 업무 Runner 밖이며 원 intent에 고정한다. legacy UUID/참조·Compute/token/hash를 Snowflake로 변환하지 않는다.
시간/NULL/큰 ID·금액/hash는 [25번](../../architecture/25-time-values-null.md), 오류는 [24번](../../architecture/24-error-contracts.md)을 따른다.

Analysis의 취소 checkpoint를 public CANCELLED enum으로 즉시 투영하지 않는다. 현재 Analysis wire/ADR-078 AP05는 별도 검토 대상이다.
ReprocessingRun의 CANCELLED는 기존 정본 상태이며 이 둘을 같은 모델로 통합하지 않는다.
