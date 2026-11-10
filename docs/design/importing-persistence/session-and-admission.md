# Session·Query·멱등·Admission 계약

상태: [상세 계약 후보](README.md)의 P01~P05. public DTO·오류 정책 채택은 [내부 HTTP 초안](../importing-http-contract-draft.md)과 Context가 우선한다.

## 소비자별 메서드

| ID / 소비자 | 메서드·입력 후보 | 반환/저장 조건 |
|---|---|---|
| P01 Query | GetByID(owner, sessionID), ListByBookID(owner, bookID, page/size), GetQualityBySessionID | 현재 parent/data Guard와 exact Session publication View. bounded items/total 같은 snapshot |
| P02 command | LoadByID(owner, sessionID) | Tx-bound parent-first 잠금·bounded Restore. forUpdate bool로 Query/command를 바꾸지 않음 |
| P03 Create/Upload·일반 변경 | Insert(session), Update(proposed, expected) | 신규 ID/version 또는 기대 version/변경 whitelist·slot·관련 Artifact version·현재 Guard |
| P04 command 멱등 | AcquireFence(owner, operation, key), CompareClaim(fence, fingerprint), Complete(claim, resourceRef) | New/Completed/Incomplete를 명시. namespace·동등성·최초 resolve 결과 결속 |
| P05 Validate/Retry | Admit(plan) | Session 전이·새 Run/Attempt/Dispatch·audit·mapping 원자 단위, AdmissionReceipt |

application은 Command/Query→Result, inbound는 req/res DTO를 소유한다. Reader/Store가 HTTP Status나 Domain 자체를 외부 DTO로 반환하지 않는다.
P04 Claim/Complete가 P03/P05와 같은 실제 Tx인지 composition과 integration test로 검증한다. 메서드 수명만 같다고 원자성이 성립하지 않는다.

## P01 — Query snapshot

우선 후보는 하나의 SELECT 안에서 owner/Account/Book/Session 상태·최대 두 Artifact/current Run·정확 Revision을 투영하는 것이다.
List는 guard root와 total을 유지하는 CTE/별도 bounded projection을 검토한다. page가 비거나 offset이 total을 넘어도
total과 정당한 parent 존재를 잃지 않는다. child 없는 Book과 foreign/deleted parent를 같은 빈 목록으로 뭉개지 않는다.
page 기본 0/20·size 1~100·`created_at DESC, id DESC`·checked offset은 기존 계약을 따른다. 이 설계에서 cursor/새 상한을 도입하지 않는다.
items/count를 여러 statement로 나누면 READ COMMITTED는 동일 snapshot이 아니므로 명시 read isolation/원자 projection을 선택·검증한다.

Session ACCEPTED 조회의 관계 후보는 아래와 같다. 실제 query에서는 owner/Book/Account·tombstone·현재 data Guard도 포함한다.

```sql
-- 설명용 exact provenance join. 실행하지 않았으며 독립적인 authorization query가 아니다.
LEFT JOIN trading_ledger_revisions r
  ON r.id = s.created_ledger_revision_id
 AND r.import_session_id = s.id
 AND r.trading_book_id = s.trading_book_id
```

ACCEPTED인데 pointer/quality/필수 관계가 없으면 CorruptStoredState이며 빈 report나 latest 1개로 대체하지 않는다.
raw-only 뒤 보존 Revision/Analysis는 data Guard로 조회한다. 원 raw generation equality/가용성을 결과 조회의 전제조건으로 복사하지 않는다.
Core [PublicationReader](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingLedgerPublicationReader.kt)의 published_at 최신 1개와 Go 후보의 exact pointer 조회 차이를 검증한다.

## P02/P03 — Command Load·Insert·Update

Load는 parent ownership을 탐색한 뒤 Account→Book→Session→Artifact 안정 ID 순서로 잠그고 불변 parent chain을 다시 확인하는 후보다.
직접 Session ID만 잠그는 우회 경로와 조회된 오래된 Book/owner를 그대로 신뢰하는 경로를 허용하지 않는다.
같은 Root 아래 writer가 모두 부모 fence에 참여해야 child 복원/CAS가 유효하다. current Run은 필요할 때 이후 잠그며 history 전체를 복원하지 않는다.

Insert는 유효한 새 RECEIVED Session·명시 ID/시각/pin을 저장하고 duplicate ID/logical key를 임의 update로 바꾸지 않는다.
Upload는 DB 밖에서 검증된 Object descriptor를 준비한 뒤 최종 Update/slot adoption·mapping을 원자 저장한다.
기존 [WritePlan](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingImportSessionWritePlan.kt)의 whitelist를 참고하되 일반 Update로 새 active Run·ACCEPTED·createdRevision을 저장하지 않는다.

```sql
-- 설명용 일반 Update CAS의 일부. 실제 허용 SET/Guard/Artifact 검증을 생략했다.
UPDATE trading_import_sessions
SET updated_at = :intent_time, version = version + 1
WHERE id = :session_id AND owner_member_id = :owner_id
  AND version = :expected_version
  AND deletion_generation = :expected_session_generation
  AND NOT deletion_pending;
```

Session n+1·변경 Artifact 각각의 expected version/overflow·관련 slot unique를 검사한다. 변화가 없더라도 현재 Guard를 검증하고
version 증가 여부를 해당 operation 계약으로 명시한다. CAS 0건 또는 child 저장 실패는 error이며 앞선 DML과 함께 rollback한다.
raw-only 삭제/retention·terminal clock은 전용 lifecycle capability가 소유하고 일반 Update에 만능 상태 patch를 추가하지 않는다.

## P04/P05 — 멱등성과 접수 원자성

P04 AcquireFence는 `(owner_member_id, operation_id, request_key)`의 직렬화만 확보한다.
현재 operation의 Guard/control 권한을 확인한 뒤 CompareClaim이 원 fingerprint/resource_ref로 신규/replay/conflict를 판정한다.
같은 business Tx의 미commit reservation/기존 row lock 등 구체 fence 전략은 FK/unique·오류 노출 순서와 함께 검증한다.
source Claim API의 비교/예외까지 Guard 앞으로 그대로 옮기지 않는다.
SQL NULL resource_id는 Incomplete다. `getLong`의 0/zero value로 Completed를 만들지 않는다. 충돌 대기 후 확인한 row가 미완료면
저장 불변식/미확정 상태로 처리하고 새 resource를 발급하지 않는다. source의 nullable schema가 별도 장기 claim 프로토콜을 뜻하지는 않는다.
Complete는 같은 claim/fingerprint·정당한 operation별 Session/Artifact/Deletion 참조에 조건부로 묶는다. duplicate 완료는 같은 참조인지 확인한다.
상태 고정 receipt와 현재 Query DTO를 구분하며 replay도 현재 권한·삭제 control을 지킨다. 원 key/fingerprint codec은 Context를 따른다.

Admit(plan)은 owner/immutable parent chain·현재 Session/두 Artifact version·fresh raw TTL·입력/VersionSet/result pair·
source generation·active Run 부재·Retry predecessor·initial dispatch identity를 검증한 뒤 Run/Attempt/Dispatch를 삽입하고
Session VALIDATING/head/version·audit·멱등 Complete를 같은 실제 Tx에서 끝낸다. **모든 사전 검사 후 첫 DML**을 시작한다.
새 row 삽입 뒤 Session CAS 실패/감사/mapping 오류는 callback error다. active partial unique만 믿고 Guard/head 검증을 제거하지 않는다.
AdmissionReceipt에는 Session/Run/dispatch ID·확정 입력 pin 식별·저장 version이 필요하며 HTTP/Compute 실행 객체는 담지 않는다.

근거: [Store adapter](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JpaTradingImportSessionStoreAdapter.kt)·[WritePlan](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingImportSessionWritePlan.kt)·[Admission](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationAdmissionAdapter.kt)·[Rows](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAdmissionRows.kt)·
[Idempotency](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingIdempotencyStoreAdapter.kt)·[V2](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql)·[V3](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql).
