# ImportSession 삭제 접수와 저장

상태: **접수·저장과 [HTTP·Main 선택](../../../engineering/IMPORT_SESSION_DELETION_HTTP_VERIFICATION.md)은 격리 구현**([접수 검증](../../../engineering/IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)), 운영 Member 권위는 미연결. 제품 의미는 Context [ADR-100 정책](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_DELETE_IMPORT_SESSION_POLICY.md)이
정본이며 이 문서는 Go의 Tx·잠금·저장만 정한다. Core의 Member 잠금 함수와 caller 권한은 후보 SQL까지이며 운영에 설치하지 않았다.
Worker와 겹치는 삭제는 [실행 설계](import-session-execution.md)를 따른다.

## 모듈과 참여 능력

Book 삭제의 [Workflow 구성](book-admission.md)을 따른다. Workflow가 Tx 순서를 조율하고, Record와 Analysis는 같은 Scope에 묶인 능력만 제공한다.

| 능력 | 책임 |
|---|---|
| Member·키 | Member 권위 공유 잠금, 원 namespace 선점, 같은 키의 원 요청 복구 |
| 대상 | 원 요청 확인, 부모부터 Session까지 잠금과 Guard, 정리 범위 판정 |
| 재처리·Analysis inventory | 정리 범위에 속한 Run의 수와 identity 저장 |
| 새 요청 저장 | 차단·generation·tombstone·요청·매핑·작업 집합을 한 번에 저장 |

`bookdelete.Target`·`RelatedCounts`를 이름만 바꿔 쓰지 않는다. Session 계약은 Session ID와 정리할 Revision ID 목록을 갖는다.

## 접수 Tx의 순서

READ COMMITTED의 쓰기 가능한 Tx 하나에서 다음 순서를 지킨다. 원격 호출은 하지 않는다.

| 단계 | 잠금·검사 | 결과 |
|---|---|---|
| 1 | Auth 소유 함수로 Member와 승인 revision을 공유 잠금 | 거절 `403`, 확인 불가 `503` |
| 2 | `trading_idempotency`에 `(owner, deleteTradingImportSession, key)`를 넣고 그 행을 `FOR UPDATE` | 같은 키의 동시 접수는 여기서 기다린다 |
| 3 | fingerprint 비교 | 다르면 대상 조회 없이 `409` |
| 4 | 완성된 매핑이면 원 요청 검증 | `202` 원 영수증 또는 `500` |
| 5 | 같은 Session의 원 요청(`remediation_of IS NULL`) 조회 | 있으면 새 키를 결속하고 `202` |
| 6 | 저장된 관계로 Account를 찾아 control 행 `FOR UPDATE` | 같은 Account의 삭제·생성과 직렬화 |
| 7 | 5의 조회를 새 statement로 반복 | 기다리는 동안 생긴 원 요청에 결속 |
| 8 | Account → Book → Session 행 `FOR UPDATE`, 각 tombstone 확인 | 아래 Guard 표 |
| 9 | Artifact 행을 ID 순서로 `FOR UPDATE` | 원본 상태 고정 |
| 10 | 정리할 Revision·Run 판정, 재처리·Analysis inventory | 다른 Session의 Revision이면 `500` |
| 11 | 새 요청 저장과 매핑 완성 | 하나라도 실패하면 전체 rollback |

Snowflake ID는 Raw-only처럼 Tx 밖에서 발급한다. ID 없이 한 번 실행해 신규 접수인지 확인하고, 신규이면 ID를 발급한 뒤
새 Tx에서 1부터 다시 검사한다. 앞 Tx의 판정은 재사용하지 않는다.

### 기존 Writer와의 잠금 순서

기존 경로도 Account → Book → Session → 그 아래 행의 순서다. 2026-12-19 `main`(43c3386)의 코드로 확인했다.

| 경로 | 순서 | 먼저 커밋한 쪽의 결과 |
|---|---|---|
| 업로드 예약·등록 | Account·Book → Session → 후보 행 | 등록이 먼저면 Artifact를 포함한다. 접수가 먼저면 등록은 `410`, 남은 후보는 복구 Worker가 정리한다. |
| 검증 접수 | 전환 gate → Member·키 → Account·Book·Session → Artifact | 먼저 만든 Run을 포함한다. 접수가 먼저면 `410`이다. |
| dispatch·poll·발행 | (dispatch·발행은 전환 gate) → Account 공유 → Book → Session → Artifact·dispatch | 발행이 먼저면 Revision을 포함한다. 접수가 먼저면 세대·`deletion_pending` 검사에서 폐기한다. |
| Raw-only·Book·Account 삭제 | Member·키 → Account control → Account → Book → … | control 행에서 직렬화한다. |

**정규화 전환 gate는 잡지 않는다.** gate의 `paused`는 새 검증과 발행을 멈추는 스위치인데 삭제는 정규화 작업을 만들지 않는다.
gate에 묶으면 전환 중에 사용자의 삭제가 거절된다. 발행과의 경합은 Book·Session 잠금이 이미 직렬화한다.

## 대상 Guard

| 잠금 뒤 상태 | 결과 |
|---|---|
| Session이 없고 Session tombstone도 없음, 또는 다른 owner | `404` |
| Session tombstone이 있거나 `deletion_pending`이지만 원 요청이 없음 | `410`. 상위 삭제가 지운 Session이 여기에 해당한다. |
| Account·Book이 ACTIVE가 아니거나 tombstone이 있음 | `410` |
| Session의 Book, Book의 Account, 각 owner가 서로 맞지 않음 | `500` |
| generation·version을 더 늘릴 수 없거나, 어느 Run의 generation이 새 Session generation 이상임 | `500` |
| 위에 해당하지 않음 | Session 상태 다섯 가지와 무관하게 접수 |

Session 행이 이미 지워진 뒤의 같은 대상 재호출은 4·5의 원 요청만으로 끝난다. Core가 만든 요청에는
`trading_deletion_session_tasks`가 없을 수 있다. Core는 접수가 아니라 Worker 선점 때 작업 집합을 만든다.
이 부재만으로 영수증을 손상으로 판정하지 않는다. scope는 `IMPORT_SESSION_SUBTREE`와 legacy `IMPORT_SUBTREE`를 모두 받는다.

## 정리할 Revision 판정

| 범위 | 조회 |
|---|---|
| 1. 이 Session이 만든 Revision | `trading_ledger_revisions.import_session_id` |
| 2. 이 Session의 evidence 행을 쓰는 다른 Revision | 이 Session의 evidence → `trading_records` → 같은 `(book, record, evidence)`의 `trading_ledger_revision_records` → Revision의 Session 비교 |
| 3. 1·2의 lineage descendant | 현재 schema에 Revision 부모 컬럼이 없어 조회할 관계가 없다. 컬럼을 추가하는 변경이 이 판정을 함께 바꿔야 한다. |

2에서 다른 Session의 Revision이 하나라도 나오면 `500`이며 아무것도 저장하지 않는다. `recordId`로 연결하지 않는다.
겹치는 두 Session은 `recordId`가 같아도 정상이다(ADR-101). 2의 조회는 Session당 record 40,000건인 두 Session에서 40ms였다. 이때 실행 계획은 전체 테이블을 읽었으므로 큰 Book에서는 계획을 다시 확인한다.

## 한 Tx에서 저장할 것

| 대상 | 변경 |
|---|---|
| Session | `deletion_pending=true`, generation +1, version +1. 읽은 generation·version을 조건으로 건다. **상태와 실패 필드는 그대로 둔다.** |
| Artifact | `ACTIVE`·`RETENTION_SCHEDULED`만 `DELETION_PENDING`으로 바꾼다. 나머지 상태는 기존 값을 유지한다. |
| Run·dispatch | 진행 중인 것을 `OBSOLETE`로 바꾸고 lease를 지운다. Run의 `deletion_generation`은 바꾸지 않는다. |
| grant | 이 Session의 읽기 grant를 모두 삭제한다. |
| tombstone | `TRADING_IMPORT_SESSION`. Artifact tombstone은 만들지 않는다. 새 Raw-only 접수는 Session 차단으로 거절된다. |
| DeletionRequest | `TRADING_IMPORT_SESSION / IMPORT_SESSION_SUBTREE`, 새 Session generation, 같은 접수 시각, `REQUEST_TIME_SNAPSHOT` |
| 매핑 | 2에서 선점한 행에 원 요청 ID |

작업 집합은 기존 테이블을 쓴다. Session 전용 부모 테이블은 만들지 않는다. `trading_deletion_session_tasks`의 한 행이
Session·Book·Account 관계를 보존한다.

| 작업 테이블 | 내용 |
|---|---|
| `…_session_tasks` | 이 Session 한 행 |
| `…_object_tasks` | 현재 Artifact 행마다 하나(최대 2). 이미 삭제된 원본은 [아래 규칙](import-session-execution.md#이미-삭제된-원본)을 따른다. |
| `…_revision_tasks` | 위 판정 1의 Revision |
| `…_runtime_tasks`·`…_dispatch_tasks`·`…_copy_tasks`·`…_worksets` | 공용 `deletionworkset.Save` |

공용 `captureRuntime`은 Account가 아닌 요청의 `current_deletion_generation`을 네 generation의 최댓값으로 계산한다.
Session 요청은 Raw-only·Account처럼 **자기 요청의 generation**을 그대로 저장하도록 분기를 추가한다.

count는 Account·Book 0, Session 1이고 Artifact·Revision은 현재 행 수다. 저장한 작업 수와 다르면 `500`으로 rollback한다.

## 재처리·Analysis inventory

지금의 Run identity([Analysis](../../../migrations/analysis/0003_run_identities_book_deletion_inventory.sql),
[재처리](../../../migrations/tradingrecord/0014_reprocessing_deletion_inventory.sql))는 Run이 속한 Book만 저장한다. identity만으로는
Session의 영향을 셀 수 없다. Analysis의 [Run 행](../../../migrations/analysis/0004_run_admission.sql)은 Revision ID를
저장하므로 Analysis는 [Session의 Run을 세고 정리한다](../../../engineering/ANALYSIS_RUN_DELETION_VERIFICATION.md). 재처리는
아직 연결이 없어 0만 허용한다.

| 상태 | 접수 |
|---|---|
| Analysis: Book의 identity마다 Run 행이 있음 | 그 Session의 Run 수와 ID를 저장한다. |
| 재처리: 그 Book에 Run identity가 하나도 없음 | Book 잠금 아래에서 확인한 정확한 0이다. 작업 집합에 0을 저장한다. |
| Run 행 없는 Analysis identity 또는 재처리 identity가 있음 | 세지 못하므로 접수하지 않는다. rollback 후 `503 TRADING_REVIEW_UNAVAILABLE`이다. |

삭제 중인 Session의 Revision은 분석 접수가 Session 행을 잠그고 거절한다. `lock_trading_book_for_run_identity`는 identity에
Revision이 없어 Account·Book만 검사한다. 재처리의 쓰기를 켜기 전에 같은 연결을 만든다.
테이블이 없거나 조회가 실패한 경우를 0으로 저장하지 않는다.

## 결과와 오류

| 결과 | 처리 |
|---|---|
| serialization·deadlock으로 rollback이 확정됨 | `409 CONCURRENT_MODIFICATION` |
| 제약 위반·손상된 매핑·범위 불일치 | `500` |
| commit 응답 유실 | 새 Tx에서 같은 키를 다시 잠가 조정한다. 확인하지 못하면 `503 DELETE_IMPORT_SESSION_OUTCOME_UNKNOWN`이다. |

공개 오류 변환은 HTTP adapter가 한다. Store의 오류에 SQL·인자·원인 문장을 붙이지 않는다.

## 선행 DDL

| DDL | 소유 | 이유 |
|---|---|---|
| `trading_ledger_revision_records (trading_book_id, record_id, source_evidence_snapshot_id)` index(V23 병합, [core-api#210](https://github.com/refinvest-dev/core-api/pull/210)) | Core Flyway | `trading_records`를 지울 때 이 FK를 행마다 검사한다. index가 없으면 [정리 시간이 급격히 늘어난다](import-session-execution.md#측정한-정리-비용). |
| `trading_ledger_allocations (revision_id, record_id)`와 `(revision_id, review_unit_id)` index(V24, [core-api#230](https://github.com/refinvest-dev/core-api/pull/230)) | Core Flyway | 기록과 unit을 지울 때 이 FK를 행마다 검사한다. 없으면 [큰 Revision의 정리가 tick 20초를 넘는다](../../../engineering/LEDGER_DELETION_SIZE_VERIFICATION.md). |
| `trading_deletion_delegated_sessions` | Go migration | [상위 삭제의 위임](import-session-execution.md#나중에-접수된-bookaccount-삭제) |
| 재처리·Analysis의 Session 작업 집합 | 각 모듈 | 0을 포함한 inventory 결과와 identity 보존 |

## 수용 조건

| 검증 | 통과 조건 |
|---|---|
| 상태 | 다섯 Session 상태에서 접수되고 상태·실패 필드가 바뀌지 않는다. |
| 키 | 같은 키 재호출, 새 키의 같은 대상, 다른 대상 충돌, 두 키의 동시 첫 접수에서 원 요청이 하나다. |
| legacy | Core가 만든 두 scope 표기, 작업 집합이 없는 요청, 누락 count를 바꾸지 않고 반환한다. |
| Guard | 부모 ARCHIVED·삭제 중, 상위 삭제가 지운 Session, 다른 owner, 어긋난 관계를 구분한다. |
| 경합 | 업로드 등록·검증 접수·grant·발행·Raw-only·Book·Account 삭제와 양쪽 커밋 순서를 확인한다. |
| 범위 | 겹치는 다른 Session은 접수를 막지 않고, 심어 둔 다른 Session의 종속 Revision은 `500`과 전체 rollback이 된다. |
| inventory | 빈 identity는 0, Revision 연결이 없는 identity는 접수 거절, 테이블 부재는 실패다. |
| 전환 gate | `paused=true`에서도 접수된다. |
| 원자성 | 각 저장 단계의 실패와 commit 응답 유실에서 일부만 남지 않는다. |
