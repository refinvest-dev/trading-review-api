# 상위 삭제의 Raw-only 의존성 설계

상태: **Book·Account 경로 모두 `COMPLETED`까지 격리 검증**. 제품 의미는 [Raw-only 접수와 저장](raw-artifact-admission.md)과
[Worker와 실제 부재](raw-artifact-execution.md#겹치는-삭제와-증거-검증)이 이미 정했고, 이 문서는 그 요구를
**현재 Go 상위 삭제(Book·Account) SQL에 어떻게 연결할지**와 검증 순서를 정한다.

## 현재 코드가 인식하는 범위

2026-12-16 `main`(c56d9a4)의 코드와 격리 PostgreSQL 실행으로 확인했다.

> 정정: 이 문서의 첫 판은 상위 삭제 SQL에 `RAW_ONLY`가 나오지 않는다는 검색 결과로 "인식하지 않는다"고 적었다.
> 틀린 결론이다. Book 증거 SQL은 요청 **범위**가 아니라 `target_type`으로 하위 Artifact·Session 삭제 요청을 찾는다.

| 항목 | 확인한 사실 |
|---|---|
| 접수 순서 | Book이 먼저 차단되면 새 Raw-only는 거절되고, Raw-only가 먼저면 원 receipt가 유지된다. 두 순서는 `TestRawArtifactAdmissionAndBookDeletionCommitOrder`가 검증한다. |
| Book의 하위 요청 인식 | `bookdeletion/cancellation_evidence_sql.go`의 `unresolved_children`이 Book의 Session·Artifact를 대상으로 한 요청 중 미완료인 것을 찾는다. `COMPUTE_RUNTIME`·`TEMPORARY_COPIES` 증거(와 `PURGING_PRIMARY` 직전 재확인)가 이를 준비 조건에 넣으므로 Raw-only가 끝나기 전에는 Book이 두 체크포인트를 기록하지 못한다. |
| 뒤 단계의 실제 결함(수정) | ④ Raw-only가 상위 접수 **전에** 끝나면 상위가 캡처한 객체 작업의 `object_key`가 NULL이다. NULL은 "위치를 모름"이라 지우지도 확인하지도 않으므로 그 작업이 미검증으로 남아 Book·Account(내부 Book)가 `RAW_OBJECTS`·`RAW_KEYS`에서 계속 대기했다. 독립 Book을 가진 Account는 그 Book이 끝나지 못해 함께 막혔다. |
| Book의 실제 결함(수정) | ① 원 Raw-only가 `FAILED`이면 remediation이 `COMPLETED`여도 원 요청이 계속 미해결로 남아 Book이 대기했다. ② Raw-only가 Book 접수 뒤에 끝나면 Artifact 행의 `object_key`가 NULL이 되어 접수 때 캡처한 locator와 달라지고 `TEMPORARY_COPIES` 확인이 `ErrIntegrity`로 막혔다. ③ Raw-only 객체 정리가 같은 locator를 캡처한 상위 요청을 경쟁 claim으로 보고 대기했다([#225](https://github.com/refinvest-dev/trading-review-api/pull/225)에서 수정). |
| Account의 하위 요청 인식 | `accountdeletion/cancellation_inventory_sql.go`의 `unresolvedAccountChildren`이 같은 구조이며 위 ①·②와 같은 결함이 있었다. 같은 방식으로 고쳤고 수정 전 실패·수정 후 통과를 확인했다. |
| Raw-only 실행 | 선점 SQL은 Account 제어 행을 identity로 읽고 ACTIVE를 요구하지 않는다. 상위가 Book을 차단한 뒤에도 Raw-only가 완료까지 진행함을 확인했다. |
| 영속 증거 | Book 요청은 어떤 Raw-only에 의존했는지를 남기지 않는다. 판정은 매번 현재 요청 행을 읽는다(D4의 2단계). |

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
| Session 삭제 | 대기는 구현 전이다. [실행 설계](import-session-execution.md#먼저-접수된-raw-only)에서 정한다. Raw-only 객체 SQL의 제외 범위에는 이미 포함한다. |

### D3. 게이트 위치

별도 게이트를 새로 넣지 않는다. 기존 `unresolved_children`이 Book의 `COMPUTE_RUNTIME`·`TEMPORARY_COPIES` 체크포인트
기록 조건에 있고, `PURGING_PRIMARY` 진입은 두 체크포인트가 모두 있어야 가능하며 `PurgePrimary`가 같은 증거를 다시 확인한다.
따라서 책임지는 Raw-only가 끝나기 전에는 Book이 행을 지우는 단계에 들어가지 못한다. 처음 설계안은 `PURGING_PRIMARY`
진입에 새 조건을 넣는 것이었으나, 같은 조건이 이미 앞 단계에 있어 중복이라 구현하지 않았다.

- 만족 조건: Raw-only 요청이 `COMPLETED`이고 네 체크포인트(`COMPUTE_RUNTIME`·`TEMPORARY_COPIES`·`RAW_OBJECTS`·`RAW_KEYS`)가 요청 구간 안에 있다. `FAILED`이면 `remediation_of`가 그 요청이고 같은 scope·target·generation인 요청이 위 조건을 만족할 때만 해소된다(`settled_children`).
- 불만족은 상위 실패가 아니다. 상위의 24시간 기한 안에서는 정상 대기이고, 기한이 지나면 기존 `Defer`가 `FAILED`와 `DELETION_PARTIALLY_COMPLETED`를 기록한다.
- 같은 locator의 정리 권한은 Raw-only가 갖는다. 상위가 먼저 접수 때 캡처한 key는 Raw-only가 `RAW_KEYS`를 기록한 뒤 Artifact 행에서 NULL이 된다. 이 불일치는 D7의 조건으로 허용하며, Raw-only가 끝났는지는 위 만족 조건이 따로 판정한다.
- 상위가 locator 없이 캡처한 객체 작업은 같은 owner·Artifact의 `COMPLETED` Raw-only 요청에 `RAW_OBJECTS`·`RAW_KEYS`가 있을 때만 부재가 입증된 것으로 본다(`deletionworkset.RawRemovedByRawOnly`). 이 경우 작업에 `verified_at`을 만들어 넣지 않고 저장소를 호출하지 않는다. Raw-only 요청이 없는 NULL locator는 D6을 따른다.
- 상위가 Raw-only의 객체·키 단계를 건너뛰고 직접 지우는 경로는 열려 있지 않다. 이는 위 대기 조건이 막는다.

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

### D6. 보존 만료로 원본이 먼저 정리된 Artifact

Core의 보존 만료 정리는 Raw-only 요청 없이 Artifact를 `DELETED`로 바꾸고 locator·키를 비운다. 상위가 그 뒤에 접수되면
객체 작업의 locator가 NULL이고 근거가 될 Raw-only 요청도 없어, 수정 전에는 `RAW_OBJECTS`에서 기한까지 대기했다.

접수 Tx는 다음을 모두 만족하는 작업에만 `verified_at`을 요청의 `requested_at`으로 기록한다(`deletionworkset.RawVerifiedAtAdmission`).

- `retention_status='DELETED'`이고 `object_key`·`wrapped_dek`·`key_version`이 모두 NULL이다.
- `deleted_at`이 유한하고 `requested_at`보다 늦지 않다.
- 그 Artifact를 대상으로 한 Raw-only 요청이 상태와 관계없이 없다. 있으면 행이 이미 `DELETED`여도 미검증으로 두고 D3의 조건으로 판정한다. Core 정리는 Raw-only가 만든 `DELETION_PENDING` 행도 처리하므로, 요청이 끝나기 전에 행만 `DELETED`일 수 있다.

그 밖의 NULL locator는 미검증으로 남고 상위는 완료되지 않는다.

**`DELETED` 행만으로 원본 부재가 입증되지는 않는다.** Core 정리는 자기 저장소 root에서만 부재를 확인하므로, Go root가
따로 있으면 그곳의 원본이 남은 채 `DELETED`가 기록될 수 있다(Core `c391852` 코드로 확인했고 서비스로 실행하지는 않았다).
부재의 근거는 `DELETED` 행과, 그 뒤 `TEMPORARY_COPIES`의 `RAW_SLOT` 확인을 합친 것이다. `RAW_SLOT`은 Session·역할로
정해지는 원본 디렉토리를 Core·Go 양쪽 root에서 확인하므로 locator가 없어도 남은 파일을 찾는다. `TEMPORARY_COPIES`가
없으면 객체 작업이 모두 `verified_at`을 가져도 `RAW_OBJECTS`를 기록하지 않는다.

남는 한계는 다음과 같다.

- `RAW_SLOT`은 남은 원본을 찾지만 지우지 않는다. 그 삭제는 대기하다가 24시간 기한에 `FAILED`가 된다. Core 정리가 Go root를 확인하지 않는 결함은 별도 작업이다.
- `RAW_SLOT`은 과거 Core의 `objects/<uuid>` 경로를 확인하지 않는다. 그 경로는 Core 정리가 자기 root에서 확인한 결과에만 의존한다.
- 수정 전에 접수된 요청의 작업은 소급해 바꾸지 않는다. `PRIMARY_DATA` 뒤에는 Artifact 행이 없어 근거를 다시 만들 수 없다. 그런 요청은 기한에 `FAILED`가 되고 별도 복구 절차가 필요하다.

### D7. 상위 접수 뒤에 비워진 locator

Core의 보존 만료 정리는 상위 삭제가 진행 중인 Artifact도 대상으로 고른다(Core `c391852` 코드로 확인했고 서비스로 실행하지는
않았다). 상위가 locator를 캡처한 뒤 행이 비워지면 캡처한 값과 현재 행이 달라진다. 수정 전에는 사본 단계, `TEMPORARY_COPIES`
확인, 행을 지우기 직전의 재확인이 모두 `ErrIntegrity`로 막혔다. Raw-only가 상위 접수 뒤에 끝나도 같은 행이 남으므로 두 경우를
한 조건으로 다룬다(`deletionworkset.LocatorClearedAfterAdmission`).

- 행이 `DELETED`이고 `object_key`·`wrapped_dek`·`key_version`이 모두 NULL이며 `deleted_at`이 유한하고 현재보다 늦지 않을 때만 불일치를 허용한다. 다른 locator로 바뀌었거나 이 중 하나라도 어긋나면 기존대로 `ErrIntegrity`다.
- `deleted_at`을 `requested_at`과 비교하지 않는다. Core는 부재를 관측한 시각을 저장하고 그 뒤에 commit하므로, 그 사이에 접수된 상위의 `requested_at`이 더 늦을 수 있다.
- **불일치를 허용할 뿐 부재를 인정하지 않는다.** 객체 작업은 캡처한 locator를 유지하고 미검증으로 남는다. `RAW_OBJECTS`는 그 파일을 Core·Go 양쪽 root에서 다시 확인한 뒤에만 기록한다. 한쪽 root에 남은 원본은 이때 제거하므로, 접수 때 locator가 이미 없던 D6과 달리 삭제가 완료될 수 있다.
- 사본 단계는 현재 행이 아니라 캡처한 locator를 저장소에 넘긴다. 그래야 남은 원본을 모르는 파일로 보고 대기하지 않는다.
- 미완료 Raw-only가 있으면 행이 비워져도 상위는 그 요청을 기다린다.

남는 한계: 실행 중인 Raw-only의 행을 보존 만료 정리가 먼저 비우면 Raw-only의 객체 SQL이 `DELETION_PENDING` 행을 요구하므로
Raw-only가 진행하지 못하고, 그것을 기다리는 상위도 기한에 `FAILED`가 된다(SQL로 확인). 두 작업의 실행 권한 경쟁은
[Raw-only 실행 설계](raw-artifact-execution.md)의 검증 항목으로 남아 있다.

## 검증 계획

선행: Raw-only fixture와 Book·Account Worker fixture를 한 격리 DB에서 함께 구성할 수 있어야 한다. 두 fixture가 같은
컬럼·테이블(`active_normalization_run_id`, `trading_artifact_read_grants`)과 같은 Session의 Artifact 하나당 evidence snapshot
하나라는 가정을 각자 세워 합치면 충돌했다. Book 쪽 `primary-data.sql`을 겹침에 안전하게 고치고
`raw_parent_fixture_test.go`의 조립 helper로 합쳤다. Account Worker fixture와의 조립은 `raw_parent_account_test.go`에 있다.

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
- 이후 제외 범위에 `IMPORT_SESSION_SUBTREE`·`IMPORT_SUBTREE`를 더했다. Session 차단 뒤에도 Raw-only가 완료까지 가는 것을
  `raw_session_overlap_test.go`가 합성 Session 요청으로 확인한다. 그 요청의 실행과 대기는 검증하지 않았다.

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

검증 표 중 Book과 내부 Book을 가진 Account 경로(Raw-only 미완료 대기, 접수 전후 완료, `FAILED`·remediation 네 경우)는 격리 PostgreSQL에서 `COMPLETED`까지 실행했다. 대기 시나리오는 `COMPUTE_RUNTIME`에서 멈추는 것까지다. 독립 Book은 Raw-only가 Book 접수 전·후에 끝난 뒤 Book이 완료되고 Account가 그 증거로 완료되는 두 경우를 실행했다.

D6은 `expired_raw_artifact_test.go`가 Book·Account 각각에서 검증한다. 수정 전 대기와 수정 후 완료, 근거가 부족한 NULL locator의 대기,
미완료 Raw-only가 있는 `DELETED` 행의 대기, `TEMPORARY_COPIES`만 없을 때의 거절, Core·Go root에 남은 원본의 발견을 확인한다.

D7은 `retention_after_admission_test.go`가 검증한다. `COMPUTE_RUNTIME`·`TEMPORARY_COPIES` 직후에 행이 비워진 Book·Account의 완료,
Core·Go root에 남은 원본의 제거, 사본 단계의 진행, 설명되지 않는 변경의 거절, 미완료 Raw-only의 대기를 확인한다.

Raw-only 근거로 NULL locator를 인정하는 조건의 반대 시나리오는 증거가 다른 Artifact의 것인 경우다. 자식 요청의 상태·체크포인트를 훼손하면 객체 단계의 기존 재확인이 먼저 `ErrIntegrity`로 거절한다.

Account의 per-item 증거(Run·사본)는 다른 테스트가 검증하므로 시드했고, remediation은 접수 경로가 아니라 합성 행으로 만들었으며, 저장소 adapter는 캡처한 객체를 부재로 답하는 fake다. 독립 Book이 진행 중일 때 접수한 Account, 독립 Book의 `FAILED`·remediation, 접수 동시성·기한·commit 응답 유실은 실행하지 않았다.

## 남은 결정과 gate

- 2단계 영속 증거의 테이블 형태와 보존 기간은 Context·Core 합의가 필요하다. 1단계는 그 결정 없이 구현할 수 있다.
- 상위의 대기 사유를 공개 상태로 노출할지는 새 공개 계약이므로 Context에서 먼저 정한다. 이 설계는 노출하지 않는다.
- Core Raw-only 중계·Raw-only 전용 위임·서비스 E2E와 운영 인계는 이 설계의 범위가 아니며 현재 없다.
