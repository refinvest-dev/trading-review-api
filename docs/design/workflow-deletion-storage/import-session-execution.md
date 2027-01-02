# ImportSession 삭제 실행과 겹치는 삭제

상태: **[구현 순서](#구현-순서)의 1~5 반영**([접수 검증](../../../engineering/IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)·[상위 실행 대조](../../../engineering/IMPORT_SESSION_DELETION_PARENT_VERIFICATION.md)·[Worker 검증](../../../engineering/IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)). 6 중 [HTTP·Main 접수](../../../engineering/IMPORT_SESSION_DELETION_HTTP_VERIFICATION.md)·[Core 중계](https://github.com/refinvest-dev/core-api/blob/939b8bafdf9aaa994dc493770b17f567aeaa02bc/engineering/IMPORT_SESSION_DELETE_RELAY.md)·[서비스 E2E](https://github.com/refinvest-dev/integration/blob/96720829e100274d6db1ba0e48d3e50168b700d6/docs/import-session-deletion-main-e2e.md)를 연결했다. 운영 인계는 남아 있다.
[접수 설계](import-session-admission.md)가 고정한 범위를 정리한다.
여섯 항목과 겹침의 의미는 [ADR-100 정책](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_DELETE_IMPORT_SESSION_POLICY.md#worker-완료와-겹치는-삭제)이
정본이다. lease·계획·I/O·저장의 분리는 [공통 실행 규칙](execution-and-checkpoints.md)을 따른다.

## 실행 단계

Book과 같은 단계를 쓴다. 한 번의 선점은 항목 하나나 체크포인트 하나를 저장하고 lease를 반환한다.

| 단계 | 할 일 | 다음 단계 조건 |
|---|---|---|
| `CANCELLING_JOBS` | Run마다 Compute 삭제 요청, Run·Session·원본·Revision의 사본 정리 | `COMPUTE_RUNTIME`·`TEMPORARY_COPIES`, 먼저 접수된 Raw-only의 해소 |
| `PURGING_PRIMARY` | DB 정리 Tx 하나, 이어서 파생 결과 확인 | `PRIMARY_DATA`·`DERIVED_RESULTS` |
| `PURGING_OBJECTS` | 보존한 위치로 원본 객체 정리, 키·grant 부재 확인 | `RAW_OBJECTS`·`RAW_KEYS` |
| `COMPLETED` | 여섯 체크포인트와 두 모듈의 부재를 한 Tx에서 확인 | — |

선점 조건은 원 요청, `TRADING_IMPORT_SESSION / IMPORT_SESSION_SUBTREE`, `REQUEST_TIME_SNAPSHOT`, 작업 집합, 자기 tombstone이다.
legacy `IMPORT_SUBTREE`와 작업 집합이 없는 Core 요청은 선점하지 않는다. 인계 전에 Core에서 끝내거나 별도로 복구한다.
Account·Book의 ACTIVE를 요구하지 않는다. 상위 삭제가 나중에 접수돼도 Session 삭제는 끝까지 진행해야 한다.

Worker는 전용 모드 `import-session-deletion`과 접두사 `TRADING_REVIEW_IMPORT_SESSION_DELETE_`를 쓰며 기본은 꺼져 있다.
Book처럼 Revision·Core 임시 파일 root가 필요하다.

### 실행 중 결과와 ACK

접수가 dispatch를 `OBSOLETE`로 바꾸고 lease를 지우므로 늦은 결과는 저장되지 않는다. 폐기 ACK를 새로 만들지 않는다.
원격 payload는 Compute의 Run 삭제가 정리하며 `ABSENT` 응답으로 확인한다. 이미 저장된 `PENDING` ACK는 DB 정리 뒤에도 남겨 전송을 마친다.

### 업로드 후보

복구 Worker는 Session 또는 Book tombstone이 있으면 TTL 전에 후보를 정리한다. Session 조건이 없으면 후보의 TTL까지
`TEMPORARY_COPIES`가 기다린다. 시작 검사는 `import_session_id` 조회 권한도 확인한다.

## DB 정리 Tx

잠금은 Account control → Account → Book → Session → 원 요청 순서다. 현재 행과 작업 집합이 같은지, 두 선행 체크포인트가 유효한지
다시 확인한 뒤 아래 순서로 지운다.

| 순서 | 대상 | 선택 기준 |
|---|---|---|
| 1 | Book의 최신 Revision 포인터 | 정리할 Revision을 가리킬 때만, 남은 Revision 중 번호가 가장 큰 것 또는 null |
| 2 | Session의 활성 Run·생성 Revision 참조 | 이 Session |
| 3 | analytics 보충 → allocation → membership → review unit → Revision | `…_revision_tasks` |
| 4 | `trading_records` | **이 Session의 evidence에 묶인 행** |
| 5 | evidence | 이 Session |
| 6 | 전송이 끝난 ACK, staging, audit, dispatch, attempt, Run | `…_runtime_tasks` |
| 7 | grant, Artifact, pin origin, Session | 이 Session |

Book 공용 `BookPrimaryRows`는 쓰지 않는다. 그 코드는 `trading_records`를 **Book 전체**로 지우고 포인터를 조건 없이 null로 바꾼다.
Session 선택자를 따로 두고, 삭제와 부재 검사가 같은 선택자를 쓰는 구조만 따른다.

포인터를 바꾸면 Book `version`을 1 늘리고 `updated_at`을 갱신한다. Book이 삭제 중이어도 같은 Tx에서 처리한다.
정리 뒤 다른 Session의 Revision 수가 줄지 않았는지 확인한다.

## 이미 삭제된 원본

TTL 정리가 끝난 원본은 `object_key`·`wrapped_dek`·`key_version`이 null이고 `DELETED`다. 위치를 모르므로 다시 확인할 수 없다.
수락된 Import는 원본이 보존 기간 뒤 이 상태가 되므로 예외가 아니라 흔한 경우다.

| 접수 시점의 원본 | 저장 |
|---|---|
| 위치가 있음 | 위치를 저장하고 Worker가 부재를 확인한다. |
| `DELETED`, 세 값이 null, 유효한 `deleted_at` | 작업의 `verified_at`을 접수 시각으로 저장한다. 실제 부재는 아래 slot 검사까지 통과해야 인정한다. |
| Raw-only가 정리함 | 위와 같다. 단, 그 요청이 미완료이면 Session도 기다린다. |
| 그 밖의 null 위치 | 확인하지 않은 채 남긴다. 완료하지 않는다. |

`DELETED`만으로 원본의 부재를 증명하지 않는다. Core 보존 Worker는 자기 root만 확인하므로, Go 원본이 다른 root에 있으면
파일이 남은 채 `DELETED`가 될 수 있다([Context 2.3](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_RAW_STORAGE_SHARING_DRAFT.md)).
그래서 `TEMPORARY_COPIES` 단계에서 Session·역할로 계산한 slot을 Core·Go root 모두에서 검사한다. 위치 없이도 남은 파일을 찾으며,
파일이 있으면 다음 단계로 가지 않는다. Worker가 그 파일을 지우지는 않으므로 별도로 정리하지 않으면 기한이 지나 `FAILED`가 된다.
이 내용은 코드로 확인했고 Session 삭제로 실행한 결과가 아니다.

Book·Account 삭제에는 [상위 의존성 D6·D7](raw-artifact-parent-dependency.md#d6-보존-만료로-원본이-먼저-정리된-artifact)로
적용했다. Session 접수는 구현할 때 같은 공용 판정을 써야 한다.

## 먼저 접수된 Raw-only

Session은 자기 Artifact를 대상으로 한 Raw-only가 네 체크포인트로 완료되거나 그 remediation이 완료될 때까지
`COMPUTE_RUNTIME`을 기록하지 않는다. 판정은 [상위 의존성 D3](raw-artifact-parent-dependency.md#d3-게이트-위치)의 `settled_children`과 같다.

- **순환 대기를 막는 수정(반영):** Raw-only의 객체 정리 SQL은 경쟁 요청에서 `IMPORT_SESSION_SUBTREE`·`IMPORT_SUBTREE`·
  `BOOK_SUBTREE`·`ACCOUNT_SUBTREE`를 제외한다. Session 범위가 빠지면 두 요청이 서로를 기다린다.
- Session 접수는 Session generation을 다시 늘린다. Raw-only 실행은 자기 요청의 generation만 비교하므로 영향받지 않는다.
- Raw-only가 먼저 끝나 위치가 null이 된 경우의 작업 집합 대조는 Book의 기존 규칙을 쓴다.

## 나중에 접수된 Book·Account 삭제

Session 삭제는 **상위가 캡처한 행을 먼저 지우는 첫 하위 요청**이다. Raw-only는 Run·Session 행을 남기므로 이 문제가 없었다.
지금의 상위 SQL은 캡처한 Session·Run·dispatch가 그대로 있어야 한다고 본다. 그래서 Session 삭제가 정상 완료된 뒤
상위 삭제가 `ErrIntegrity`로 멈춘다.

**상위는 진행 중인 Session 요청이 있는 Session을 작업 집합에서 빼고 그 요청에 위임한다.**
Account가 독립 Book 요청에 위임하는 방식과 같다.

| 항목 | 규칙 |
|---|---|
| 기록 | `trading_deletion_delegated_sessions(request_id, session_id, book_id, session_request_id, session_generation, artifact_count, ledger_revision_count)`. 기본 키는 `(request_id, session_id)`다. |
| 시점 | 상위 접수 Tx. 상위가 차단한 뒤에는 새 Session 요청이 생기지 않으므로 목록이 닫힌다. |
| count | 상위의 요청 시점 count에는 위임한 Session도 포함한다. 작업 수와 대조할 때 위임분을 더한다. |
| 작업 | 상위는 위임한 Session의 Run·사본·원본을 처리하지 않는다. 같은 자원의 정리 권한은 하나다. |
| 대조 | 살아 있는 행과 비교할 때 위임한 Session을 제외한다. 위임 요청이 여섯 체크포인트로 완료되고 그 Session 행이 없어야 다음 단계로 간다. |
| 실패 | 위임 요청이 `FAILED`이면 remediation이 완료될 때까지 기다린다. 기한이 지나면 상위도 `FAILED`다. |

상위 SQL이 완료된 Session만 골라 예외 처리하는 방식은 택하지 않는다. Book·Account의 Run·사본·집계 SQL이 모두 살아 있는 Session 행을
조인하므로 고칠 곳이 많고, 같은 Run을 두 요청이 Compute에 지우게 된다.

상위가 이미 접수된 뒤 도착한 Session 삭제는 `410`이다. 이 위임을 적용하기 전에는 Session 삭제 접수를 켜지 않는다.

## 확인한 사실

아래는 구현 순서의 1·2를 반영하기 전에 확인한 내용이다. 2026-12-19에 Core migration 16개(V1~V22의 trading 파일)와 Go migration 9개를 일회용 PostgreSQL 17에 적용하고
합성 행으로 실행했다. Book·Raw-only SQL은 `main`(43c3386)의 상수를 그대로 썼고, 접수·정리·위임은 시험용 SQL이다.
Go 코드나 Worker를 실행한 결과가 아니다.

| 확인 | 결과 |
|---|---|
| 같은 `recordId`를 가진 세 Session을 차례로 정리 | 남은 Session의 record·membership이 그대로다. FK 위반이 없다. |
| 최신 포인터 | 중간 Revision 삭제는 변경 없음, 최신 삭제는 이전 Revision, 마지막 삭제는 null |
| 다른 Session의 종속 Revision | 정상 자료 0건, 심어 둔 이상 자료 1건 |
| Session 정리 뒤 Book의 `COMPUTE_RUNTIME`·`TEMPORARY_COPIES` 대조 | 둘 다 불일치로 판정된다. 행을 남긴 대조군은 통과한다. |
| 위임을 적용한 같은 대조 | 진행 중에는 대기, 완료 뒤 통과 |
| Raw-only 객체 정리와 상위 scope | `BOOK_SUBTREE`는 진행, `IMPORT_SESSION_SUBTREE`는 대기 |
| TTL로 정리된 원본의 Book `RAW_OBJECTS` | 부재로 인정되지 않는다. |

### 측정한 정리 비용

두 Session이 있는 Book에서 하나를 정리한 시간이다. 한 PC의 합성 자료이므로 절대값이 아니라 증가 양상을 본다.

| Session의 record 수 | index 없음 | index 있음 |
|---|---|---|
| 20,000 | 51.4초 | 1.2초 |
| 40,000 | 194.2초 | 1.9초 |

`trading_records` 행을 지울 때마다 `trading_ledger_revision_records`의 FK를 검사하는데 그 컬럼에 index가 없다.
Worker 기본값은 tick 20초, lease 1분이므로 index 없이는 이 크기를 정리하지 못한다. 시간이 초과되면 Tx가 rollback되어 같은 일을 반복한다.
Book 삭제도 같은 영향을 받는다. Session 하나, record 20,000건인 Book에서 5.9초가 0.8초로 줄었다.
**이 index는 Session 삭제 Worker를 켜기 위한 선행 조건이다.** Core migration V23으로 병합됐다([core-api#210](https://github.com/refinvest-dev/core-api/pull/210)). 운영 DB 적용은 확인하지 않았다.
후속(2026-12-26): V23만으로는 부족하다. allocation이 많은 Revision에는 [`trading_ledger_allocations`의 index 두 개](../../../engineering/LEDGER_DELETION_SIZE_VERIFICATION.md)가 더 필요하다. Core V24([core-api#230](https://github.com/refinvest-dev/core-api/pull/230))로 작성했다.

## 구현 순서

| 순서 | 변경 | 먼저 하는 이유 |
|---|---|---|
| 1 | Core index migration(병합) | 독립적이며 기존 Book·Account 삭제에도 필요하다. |
| 2 | Raw-only 객체 SQL의 상위 scope, 업로드 후보 복구, TTL 원본 규칙(반영) | 기존 동작을 좁게 고치며 Session 접수 전에 검증할 수 있다. |
| 3 | 접수 Store·Workflow, inventory, 위임 테이블과 상위 접수(반영) | 위임 없이 Session 요청을 만들지 않는다. |
| 4 | 상위 실행의 위임 대조(반영) | Session 완료 뒤 상위가 진행하는지 확인한다. |
| 5 | Session Worker(반영) | 접수와 별도로 켠다. |
| 6 | HTTP·Main(반영), Core 중계(반영), 서비스 E2E(반영) | ADR-100의 순서 |

## 수용 조건

| 검증 | 통과 조건 |
|---|---|
| 남은 Session | 겹치는 두 Session 중 하나를 지운 뒤 남은 Revision의 `ledgerContentHash`가 저장된 행으로 다시 계산된다. |
| 포인터 | 이전 Revision·null·변경 없음, 접수와 정리 사이에 다른 Session이 발행한 경우 |
| Raw-only 먼저 | 진행 중·완료·`FAILED`·remediation에서 각각 대기·진행·대기·진행한다. |
| 상위 나중 | Book, 내부 Book의 Account, 독립 Book의 Account가 위임한 Session의 전·후 완료에서 `COMPLETED`가 된다. |
| 위임 실패 | Session 요청이 `FAILED`이면 상위가 완료되지 않는다. |
| 원본 | TTL로 정리됨, 하나만 있음, 없음, 위치를 모르는 경우. `DELETED`인데 Core 또는 Go root에 파일이 남아 있으면 완료되지 않는다. |
| 재시작 | 각 단계의 lease 상실, 저장 응답 유실, 24시간 초과 |
| 규모 | 지원 최대 원본으로 만든 record 수에서 정리 Tx가 tick 안에 끝난다. |

## 남은 결정

- **Revision 번호 재사용:** 발행은 남은 Revision의 최대 번호에 1을 더한다. 최신 Revision을 지우면 다음 발행이 같은 번호를 받는다.
  ID는 다르고 제약도 어기지 않는다. 현재 방식을 유지하고 "번호는 살아 있는 Revision 사이에서만 유일하다"고 Context에 명시하는 안을 권한다.
  번호를 영구히 유일하게 하려면 Book에 별도 카운터가 필요하다.
- 운영 활성화는 [ADR-097 인계 순서](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_DELETION_HANDOFF_POLICY.md#운영-인계-순서)를 따른다.
