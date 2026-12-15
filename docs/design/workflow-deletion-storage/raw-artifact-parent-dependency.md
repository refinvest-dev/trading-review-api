# 상위 삭제의 Raw-only 의존성 설계

상태: **구현 전 설계안**. 코드·DDL·테스트는 추가하지 않았다. 제품 의미는 [Raw-only 접수와 저장](raw-artifact-admission.md)과
[Worker와 실제 부재](raw-artifact-execution.md#겹치는-삭제와-증거-검증)이 이미 정했고, 이 문서는 그 요구를
**현재 Go 상위 삭제(Book·Account) SQL에 어떻게 연결할지**와 검증 순서를 정한다.

## 현재 코드가 인식하는 범위

2026-12-15 `main`(75b072c)의 코드를 읽어 확인했다. 실행해서 재현한 결과가 아니다.

| 항목 | 확인한 사실 |
|---|---|
| 접수 순서 | Book이 먼저 차단되면 새 Raw-only는 거절되고, Raw-only가 먼저면 원 receipt가 유지된다. 두 순서는 `TestRawArtifactAdmissionAndBookDeletionCommitOrder`가 검증한다. |
| Book·Account 접수 | `bookdeletion/write.go`·`accountdeletion/write.go`는 요청 범위를 `BOOK_SUBTREE`·`ACCOUNT_SUBTREE`로만 다룬다. 같은 대상의 `RAW_ONLY` 요청을 읽거나 자기 요청에 고정하지 않는다. |
| Book·Account 실행 | `deletionworkset/book_primary.go`는 접수 때 캡처한 작업 목록으로 행을 지운다. 진행 중인 Raw-only 요청이 같은 Artifact·Session을 아직 쓰는지 확인하는 조건이 없다. |
| Raw-only 실행 | 선점 SQL(`artifactdeletion/execution_sql.go`)은 Account 제어 행을 identity로 읽고 ACTIVE를 요구하지 않는 것으로 보인다. 상위가 차단된 뒤의 계획·완료 Tx도 같은지는 테스트로 확인해야 한다. |
| Account의 독립 Book 대기 | `accountdeletion/book_dependency.go`는 독립 Book 요청이 `COMPLETED`인지만 확인한다. Book 안의 Raw-only 의무는 그 Book의 완료 조건에 들어 있어야 의미가 있다. |

따라서 "두 요청이 모두 접수된 뒤 상위 Worker가 진행하는 구간"이 설계에는 있으나 구현·검증이 없다.

## 보호할 불변식

1. 상위 삭제는 진행 중이거나 미해결인 Raw-only의 locator·정리 권한·범위 증거를 purge로 없애지 않는다.
2. 상위 삭제는 하위 Raw-only가 실제 부재까지 끝났거나 remediation으로 입증되기 전에 `COMPLETED`가 되지 않는다.
3. Raw-only는 상위 차단 뒤에도 자기 lease·계획으로 계속 진행하며 상위의 상태를 기다리지 않는다. 의존은 상위→Raw-only 한 방향이다.
4. 상위 count에 하위 Raw-only의 count를 더하지 않는다. 같은 원본의 정리 권한을 두 요청이 동시에 갖지 않는다.
5. 새 공개 오류·상태 값을 만들지 않는다. 대기는 기존 정상 대기, 기한 초과는 기존 `DELETION_PARTIALLY_COMPLETED`를 쓴다.

## 설계 결정

### D1. 의존 집합은 상위 접수 시점에 닫힌다

상위 차단이 commit된 뒤에는 같은 Book·Account 아래 새 Raw-only가 접수되지 않는다. 그러므로 상위 접수 Tx가 본 Raw-only
요청 집합이 곧 최종 의존 집합이다. 집합은 `requested_scope='RAW_ONLY'`, `target_type='TRADING_SOURCE_ARTIFACT'`이고
요청의 `trading_deletion_session_tasks`가 가리키는 `book_id`·`account_id`가 상위 범위에 속하는 모든 요청이다.
상태가 `COMPLETED`·`FAILED`인 요청도 포함한다. 이 완결성은 Raw-only 접수와 상위 접수가 같은 Account 제어 행을 잠그는
성질에 기대므로 두 커밋 순서 테스트에 동시 접수 경합을 추가해 확인한다.

### D2. 어느 상위가 어떤 요청을 책임지는가

| 상위 | 책임지는 Raw-only |
|---|---|
| Book 삭제 | 그 Book에 속한 모든 Raw-only 요청. |
| Account 삭제 | 내부 Book(`live_at_admission`이고 `independent_request_id IS NULL`)에 속한 요청. 독립 Book 요청이 있는 Book은 그 Book 요청이 책임지고, Account는 기존처럼 그 Book의 `COMPLETED` 증거만 소비한다. 같은 Raw-only를 두 요청이 책임지지 않는다. |
| Session 삭제 | 미구현이므로 이번 범위가 아니다. |

### D3. 게이트 위치

게이트는 상위 요청이 DB 행을 지우기 **직전**과 **완료 직전**에 둔다.

- 단계 이전(`PURGING_PRIMARY` 진입)과 `PRIMARY_DATA` 확정 Tx에서, 책임지는 Raw-only가 모두 만족 조건이면 진행하고 아니면 상위를 그 단계에 머무르게 한다.
- `COMPUTE_RUNTIME`·`TEMPORARY_COPIES` 확인은 막지 않는다. Compute 부재 확인과 임시 사본 정리는 요청 ID·generation별로 독립이며 멱등이다. 겹쳐 실행해도 서로의 증거를 쓰지 않는다.
- 만족 조건: Raw-only 요청이 `COMPLETED`이고 네 체크포인트(`COMPUTE_RUNTIME`·`TEMPORARY_COPIES`·`RAW_OBJECTS`·`RAW_KEYS`)가 있으며 같은 target·generation이다. `FAILED`이면 `remediation_of`가 그 요청이고 같은 scope·generation인 `COMPLETED` 요청이 있을 때만 만족한다.
- 불만족은 상위 실패가 아니다. 상위의 24시간 기한 안에서는 정상 대기이고, 기한이 지나면 기존 `Defer`가 `FAILED`와 `DELETION_PARTIALLY_COMPLETED`를 기록한다.

게이트를 PURGING_PRIMARY 앞에 두면 Raw-only가 끝난 뒤에야 Artifact·Session 행이 지워진다. 그 결과 Raw-only의 `PURGING_PRIMARY`·객체 정리가 대상 행을 잃고 `FAILED`가 되는 경로와, 상위의 객체 정리가 같은 locator를 중복 삭제하는 경로가 함께 막힌다.

### D4. 저장 방식은 두 단계로 나눈다

| 단계 | 내용 | DDL |
|---|---|---|
| 1. 조회 게이트 | D3의 게이트를 기존 `trading_deletion_requests`·`trading_deletion_session_tasks`·`trading_deletion_checkpoints`를 읽는 조건으로 구현한다. 의존 집합은 D1의 질의로 매번 계산한다. | 없음 |
| 2. 영속 증거 | 상위 요청에 `(request_id, raw_request_id, raw_generation, raw_version, raw_completed_at, verified_at)` 의존 증거를 남기고 원 접수 때 집합을 고정한다. `trading_account_deletion_book_proofs`와 같은 형태(원 요청 FK·완료 시각 대조·재시도 시 같은 증거 재읽기)를 따른다. | 새 테이블 |

1단계로 진행 중 경합의 안전성은 확보되지만, Raw-only 요청 행이 보존 기간 뒤에 사라지면 상위의 "무엇을 확인했는가"를
사후에 재구성할 수 없다. 설계 문서가 요구하는 "자기 요청의 dependency proof"는 2단계에서 충족한다. 2단계는 Core Flyway
스키마와 맞물리는 DDL이므로 Context·Core 결정 전에는 이 저장소에서 확정하지 않는다.

### D5. 보류하는 선택

- Raw-only가 상위 차단 중에도 끝까지 가도록 선점·계획·완료 Tx가 상위 ACTIVE를 요구하지 않음을 테스트로 먼저 확인한다. 요구한다면 Raw-only 쪽을 고쳐야 하며, 이것이 이 설계의 선행 확인이다. 결과는 아래 "선행 확인 결과"에 있다.
- 상위가 Raw-only를 직접 실행하거나 Raw-only 요청을 상위 요청으로 병합하는 방식은 택하지 않는다. 같은 원본의 정리 권한이 둘이 되고 원 count가 바뀐다.
- 상위가 Raw-only를 기다리다 기한을 넘기는 경우의 운영 절차(어느 쪽을 remediation할지)는 운영 인계 범위다.

## 검증 계획

선행: Raw-only fixture와 Book·Account Worker fixture를 한 격리 DB에서 함께 구성할 수 있어야 한다. 두 fixture가 같은
컬럼·테이블(`active_normalization_run_id`, `trading_artifact_read_grants`)과 같은 Session의 Artifact 하나당 evidence snapshot
하나라는 가정을 각자 세워 합치면 충돌했다. Book 쪽 `primary-data.sql`을 겹침에 안전하게 고치고
`raw_parent_fixture_test.go`의 조립 helper로 합쳤다. Account Worker fixture와의 조립은 아직 하지 않았다.

### 선행 확인 결과

격리 PostgreSQL에서 Raw-only가 먼저 접수된 뒤 Book 차단이 commit된 상태로 Raw-only를 완료까지 진행했다
(`TestRawArtifactContinuesToCompletionAfterTheBookIsBlocked`).

- 선점·취소·정규화·사본·키·완료 Tx는 Book 차단에 막히지 않았다.
- **객체 단계는 막혔다.** Raw-only의 객체 정리 SQL(`artifactdeletion/object_sql.go`)은 같은 locator를 가진 **다른 요청**의
  객체 작업이 있으면 다른 claim으로 보고 대기한다. Book 접수가 같은 Artifact를 자기 객체 작업으로 캡처하므로 Raw-only는
  상위 요청이 사라지기 전까지 진행하지 못했다. 이대로 D3의 게이트를 넣으면 상위는 Raw-only를, Raw-only는 상위를 기다리는
  순환 대기가 된다.
- 그래서 같은 Artifact·Session·역할을 캡처한 `BOOK_SUBTREE`·`ACCOUNT_SUBTREE` 요청(같은 owner)은 경쟁 claim으로 보지 않도록
  Raw-only 객체 SQL을 좁게 고쳤다. 다른 Artifact가 같은 locator를 쓰거나 다른 종류의 요청이 잡은 경우는 기존대로 대기한다.
  원본·키 정리 권한은 Raw-only가 갖고, 상위는 이후 부재만 확인한다는 D3의 단일 권한 규칙과 일치한다.
- 상위가 같은 locator를 먼저 정리하는 경로는 이번에 막지 않았다. 그것은 게이트(다음 단계)가 맡는다.

| 검증 | 통과 조건 |
|---|---|
| 선행 확인 | 상위 차단 뒤 Raw-only 선점·계획·완료 Tx가 계속 진행한다. |
| Raw-only 먼저, 상위 나중 × Book | Raw-only가 `REQUESTED`·진행 중·`COMPLETED`·`FAILED`(remediation 없음/있음)일 때 상위는 각각 대기·대기·진행·대기·진행한다. 대기 중 Artifact·Session 행이 남아 있다. |
| 같은 순서 × Account | 내부 Book 아래 Raw-only, 독립 Book 아래 Raw-only 두 경우에 같은 결과이며 독립 Book의 요청은 Account가 중복 책임지지 않는다. |
| 상위 먼저 | 새 Raw-only 거절과 원 receipt 유지가 그대로이며 상위 게이트가 원 요청을 의존 집합에 포함한다. |
| 접수 동시성 | 두 접수를 서로 다른 연결에서 교차 commit해도 의존 집합에 누락이 없다. |
| 기한 | 상위 24시간이 지나면 `DELETION_PARTIALLY_COMPLETED`로 `FAILED`가 되고 하위 요청은 영향받지 않는다. |
| 재시작·commit 응답 유실 | 게이트 통과·대기 판정이 같은 원 요청으로 재현된다. |
| 중복 정리 | 같은 locator에 대해 Raw-only와 상위의 객체 정리가 겹치지 않으며 상위의 `RAW_OBJECTS`가 NULL locator를 증거 없이 부재로 처리하지 않는다. |

위 표는 이번 문서에서 실행하지 않았다.

## 남은 결정과 gate

- 2단계 영속 증거의 테이블 형태와 보존 기간은 Context·Core 합의가 필요하다. 1단계는 그 결정 없이 구현할 수 있다.
- 상위의 대기 사유를 공개 상태로 노출할지는 새 공개 계약이므로 Context에서 먼저 정한다. 이 설계는 노출하지 않는다.
- Core Raw-only 중계·Raw-only 전용 위임·서비스 E2E와 운영 인계는 이 설계의 범위가 아니며 현재 없다.
