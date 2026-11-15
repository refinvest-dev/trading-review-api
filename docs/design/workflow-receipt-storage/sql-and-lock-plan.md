# receipt SQL·잠금 순서 후보

상태: **문서에만 있는 실행 전 SQL 단편**. `candidate_*`, `:parameter`는 설명용이며 실행 가능한 migration/완전 Use Case가 아니다.
READ COMMITTED·같은 실제 Tx·[ADR-0001](../../adr/0001-transaction-bound-capabilities.md)을 유지한다. KMS/Compute/Object I/O는 Tx 밖이다.

## 1. profile 권위를 먼저 잠근다

```sql
SELECT active_lookup_epoch, mode, row_version
FROM candidate_receipt_profile
WHERE profile_id = :profile_id
FOR SHARE;
```

미리 준비한 immutable crypto profile/epoch가 현재 값과 다르면 Tx를 끝내고 필요한 key를 준비해 새 Tx로 검증한다. 잠금 중 KMS 호출 금지다.
일반 mutation은 mode가 허용할 때만 진행한다. old cached epoch의 process가 재개돼도 DB profile 확인을 생략하지 못한다.
FOR SHARE는 다른 SHARE 독자를 허용하면서 해당 row 갱신을 막는 후보다. KEY SHARE는 비-key profile 갱신까지 막는 대용이 아니다.
회전은 별도 정비 권한으로 profile을 먼저 FOR UPDATE/조건부 갱신해 MAINTENANCE로 바꾸고 기존 writer를 drain한다. key/parent를 잡은 뒤 profile exclusive로 upgrade하지 않는다.
모든 mutation의 shared row 비용·정비 대기/timeout은 실제 수용 gate다. global profile row가 무비용이라는 성능 주장은 하지 않는다.

## 2. row가 없는 key도 namespace fence를 얻는다

```sql
SELECT pg_advisory_xact_lock(:namespace_lock_key);

SELECT slot_incarnation
FROM candidate_receipt_lookup
WHERE lookup_epoch = :active_epoch AND owner_member_id = :owner_id
  AND operation_class = :operation_class AND lookup_tag = :lookup_tag;
```

transaction-level advisory fence를 권고 후보로 둔다. session advisory lock은 pool 반환 뒤 수명이 남을 수 있어 이 후보에 쓰지 않는다.
namespace_lock_key는 현재 epoch에서 같은 owner/operation/exact key가 같은 값이 되도록 보호 tag에서 결정하는 내부 signed64 표현 후보다.
이는 공개/논리 hash가 아니다. 실제 namespace 전용 key-space/고정 byte 변환/벡터와 다른 advisory 사용자 충돌을 검증한다.
64bit lock key 충돌은 보수적 직렬화만 유발해야 한다. 최종 identity는 full tag unique·인증된 capsule/exact key로 확인한다. 다른 key를 Replay로 합치지 않는다.
advisory는 참여 규약이며 DB가 모든 writer에 자동 강제하지 않는다. [물리 제약](physical-model.md)·bound Store/권한·전체 writer 수용이 함께 필요하다.

같은 snapshot의 INSERT/CTE fallback으로 miss를 결론내리지 않는다. fence 획득 뒤 별도 statement의 현재 lookup을 사용한다.
이는 이 Tx의 신규 admission 판정 입력이며 과거 UNKNOWN/rollback 증거가 아니다. 원 operation/권위 복구를 생략하지 않는다.

## 3. 기존 slot 또는 신규 admission

```sql
SELECT slot_incarnation, owner_member_id, operation_class, mode, row_version
FROM candidate_receipt_slot
WHERE slot_incarnation = :observed_incarnation
FOR UPDATE;
```

기존 slot을 먼저 잠근 뒤 필요한 lookup row를 잠근다. parent/Guard/control은 그 다음 공통 rank다. 여러 row JOIN의 FOR UPDATE 나열만으로 실제 순서를 입증하지 않는다.
Worker도 profile SHARE → 현재 tag discovery → 같은 advisory fence → expected incarnation의 slot/lookup 재검증 순서다. discovery는 잠금/현재 권위가 아니고 stale이면 재계획한다.
기존 slot이 없다고 새 빈 예약을 만들지 않는다. 원 work/효과 receipt와 현재 control로 이미 처리됨/UNKNOWN/결손을 구분한다.

새 key는 아직 slot row를 먼저 만들 필요가 없다. advisory fence를 유지한 채 현재 owner/Guard·exact source·논리/retry·Run/Dispatch 또는 No-Run 근거를 검증한다.
검증된 decision과 신규 slot/lookup/ledger/binding을 같은 Tx에서 저장한다. child FK 때문에 새 slot을 먼저 INSERT할 수 있지만 별도 commit/미완성 slot 공개는 금지한다.
이후 신규 private row 삽입은 이미 다른 Tx가 볼 수 있는 낮은 rank row를 뒤늦게 잠그는 동작과 구분한다. 실제 FK/unique·incarnation 충돌 오류는 rollback해 처리한다.
예상 밖 constraint 오류로 실패한 Tx 안에서 SELECT를 계속하거나 ON CONFLICT UPDATE로 다른 slot에 재결속하지 않는다.

## 4. 공통 상대 순서

```text
receipt profile SHARE (해당 mutation)
 → namespace advisory fence → 기존 slot → 필요한 lookup rows
 → carrier 집합 → Account → Book → 필요한 Session/Artifact → NormalizationRun
 → current Guard/semantic 비교 → typed logical fences
 → ReprocessingRun → AnalysisRun → Dispatch → DeletionRequest/control
 → closure/workset/item → 필요한 payload/binding/Stage/ACK/resource 잠금
 → 현재 claim/control/clock 최종 검증
 → payload 변경/slot CAS/원 효과 receipt·checkpoint → COMMIT
```

Guard는 필요한 source/현재 target 집합을 안정 순서로 확보한다. 앞 rank row가 추가 발견되면 현재 Tx를 끝내고 재계획한다.
queue-only claim·부모-first plan은 먼저 commit하고 이 순서의 새 실행 Tx로 진입한다. control/parent 잠금 안에서 namespace/profile을 추가하지 않는다.
기본은 key당 짧은 Tx다. 여러 key가 필요하면 실제 advisory lock key의 signed64 순서로 정렬/중복 제거하고 그 뒤 slot 순서도 고정한다. full tag 순서만으로 줄인64bit lock의 순서가 보장되지는 않는다.
FK의 implicit key-share·unique/ON CONFLICT·trigger·여러 scope/공유 자원 adoption까지 전체 graph로 검증한다. 기존 Analysis/Record 계약이 별도 commit하지 않는다.

## 5. retirement CAS 단편

```sql
UPDATE candidate_receipt_slot
SET mode = 'BLOCKED', row_version = row_version + 1
WHERE slot_incarnation = :expected_incarnation
  AND owner_member_id = :owner_id AND operation_class = :operation_class
  AND mode = 'LIVE' AND row_version = :loaded_current_version
RETURNING row_version;
```

현재 control·claim epoch/nonce/lease·phase·anchor revision은 같은 Tx에서 관련 work/control을 공통 rank로 잠근 뒤 검증한다. 이 단편 자체가 그 조건을 모두 입증하지 않는다.
payload DELETE·binding 최소화·slot CAS·work checkpoint/원 효과 receipt는 모두 성공해야 commit한다. CAS0이면 원인을 분류하고 앞선 DML까지 rollback한다.
이미 BLOCKED인 작업은 원 operation/item receipt를 확인해 exact replay 또는 stale/integrity로 분류한다. mode만 같다고 임의 완료 처리하지 않는다.
원장 purge 뒤에도 lookup/slot/capsule은 유지된다. 원 row 삭제 commit→나중 marker 생성은 금지한다. 외부 copy 부재 확인은 별도 durable intent/I/O/finish다.

## 6. release·회전·Reader

release는 같은 profile/namespace/slot 순서를 사용한다. 현재 모든 blocking control·anchor/완료·post-lock clock·payload 실제 부재와 원 UNKNOWN 해소를 확인한 뒤 child aliases/binding→slot을 같은 Tx에서 제거한다.
old worker는 slot incarnation이 다르면 새 예약을 해제할 수 없다. lookup miss·날짜 경과만으로 live/UNKNOWN key를 해제하지 않는다.
회전 backfill은 MAINTENANCE에서 명시 정비 capability만 사용하며 profile→namespace→slot 순서를 지킨다. shadow epoch는 비권위다.
활성화 Tx는 profile exclusive를 먼저 얻어 현재 권위/coverage와 모든 mutation 차단을 검증하고 epoch/profile version을 원자 변경한다. old writer는 새 DB profile에서 거절/재준비한다.
일반 Reader는 mutation/advisory claim 없이 현재 권위 profile·lookup/slot·승인 Guard의 일관된 snapshot을 사용한다. cached crypto epoch 불일치를 key miss로 투영하지 않는다.

근거: [PostgreSQL row/advisory locks](https://www.postgresql.org/docs/17/explicit-locking.html)·
[advisory functions](https://www.postgresql.org/docs/17/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS)·
[READ COMMITTED](https://www.postgresql.org/docs/17/transaction-iso.html).
공식 문서 대조만 수행했다. 새 SQL 실행·pg_locks/EXPLAIN·실제 DB 경합/성능/UNKNOWN 수용은 아직 없다.
