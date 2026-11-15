# receipt 물리 relation·FK·인덱스 후보

상태: **실행하지 않은 물리 설계안**. `candidate_receipt_*` 이름/타입은 검토용이며 migration/실제 table을 생성하지 않는다.
Record 소유이며 Workflow Aggregate/table/engine은 추가하지 않는다. [제품 경계](contract-boundaries.md)·[Tx-bound 규칙](../../adr/0001-transaction-bound-capabilities.md)을 따른다.

## 여섯 relation의 역할

| relation 후보 | 주요 column/타입 후보 | key/관계 |
|---|---|---|
| candidate_receipt_profile | profile_id smallint·active_lookup_epoch bigint·mode text·row_version bigint·codec/crypto metadata ref | 단일 권위 profile row. secret/plaintext key 없음 |
| candidate_receipt_slot | slot_incarnation uuid·owner_member_id bigint·operation_class text·mode text·row_version bigint·key_capsule bytea·capsule_profile | incarnation PK. LIVE/BLOCKED는 내부 저장 표현이며 public Run 상태 아님 |
| candidate_receipt_lookup | lookup_epoch bigint·owner_member_id bigint·operation_class text·lookup_tag bytea·slot_incarnation uuid | unique(epoch,owner,operation,tag), unique(epoch,slot). slot FK RESTRICT |
| candidate_receipt_ledger | slot_incarnation uuid·request_profile/codec·decision_kind/code·run_ref/identity_profile·decision_at timestamptz·payload_ciphertext bytea·payload_version bigint | slot PK/FK RESTRICT. 원 descriptor/필수 witness/audit의 암호화 document |
| candidate_receipt_diagnostic | slot_incarnation uuid·diagnostic_id/role·decision_at/expires_at timestamptz·codec/crypto metadata·payload_ciphertext bytea | bounded child PK·slot FK RESTRICT. 추가 진단만 |
| candidate_receipt_scope_binding | slot_incarnation uuid·binding_id·carrier_ref·scope_kind·binding_role·generation·control_ref/anchor_revision/policy/expiry | slot FK RESTRICT·stable control/carrier FK 후보. business root 내용/FK 없음 |

신규 업무 Aggregate는 Snowflake다. slot_incarnation의 UUID 후보는 공개 Aggregate ID가 아닌 기술 예약 incarnation이며 같은 key 재접수 때 새 값이다.
legacy 업무 ID/UUID·hash/token을 변환하지 않는다. run_ref는 검증된 typed opaque 참조와 identity profile을 보존하며 원장 제거 시 함께 정리한다.
Run 물리 key/legacy mapping이 확정되지 않아 현재 run_ref의 정확 FK는 미확정이다. 최종 DDL 전에 실제 Run schema와 같은 Tx 존재/소유·decision 결속 및 가능한 FK를 검증한다. text 하나로 완전 정합성이 보장된다고 하지 않는다.
slot은 owner+operation 예약과 최소 key 참조만 보유한다. 원 descriptor/Config/reason/Run/result를 header나 scope binding에 남기지 않는다.
owner_member_id는 현재 Member 참조 의미이나 Member row 생존을 강제하는 FK/cascade를 두지 않는다. 최소 삭제 control 목적의 제한 보존이며 익명 정보가 아니다.
lookup의 owner/operation과 slot의 값은 복합 FK `(slot_incarnation, owner_member_id, operation_class)`로 일치시키는 후보다. 참조 대상 slot의 동일 조합 UNIQUE도 필요하다.
profile은 profile_id=1인 단일 row CHECK·non-null positive epoch/version과 지원 mode를 후보로 둔다. 여러 active profile을 Book/tenant별 namespace 분리로 도입하지 않는다.
binding의 owner/carrier/control 일치도 최종 control schema의 복합 제약 가능성과 같은 Tx 권위 검증을 함께 검토한다. scalar ref의 존재만으로 소유권을 증명하지 않는다.

## scope binding의 두 수명

live binding은 원 Book/관련 source의 불변 control carrier ref와 삭제 영향 종류를 결속한다. Raw copy 정리만 필요한 관계와 원 receipt 전체를 차단/삭제할 관계를 구분한다.
Raw-only를 retained Ledger/Analysis/Book 원장 전체의 BLOCKED 전환으로 해석하지 않는다.
관련 명시 삭제가 발생하면 현재 control을 검증해 필요한 원장을 정리하고 binding을 최소 차단/control 참조로 축소한다. source 원문/lineage/Config를 차단 자료로 남기지 않는다.
여러 삭제/coverage가 겹치면 기존 control의 유효한 blocking 관계를 모두 확인한다. scope_binding의 과거 scalar expiry 하나가 현재 control/overlap/remediation 권위를 대체하지 않는다.
미완료/FAILED·anchor 미정이면 차단 유지다. 정당한 해제는 현재 필요한 모든 control/coverage와 anchor를 검증한다. 임의 successor/재시도로180일 clock을 연장하지 않는다.
carrier/control의 실제 물리 모델/기존 미채택 control 정책 gap은 남아 있다. 별도 receipt 전용 삭제 Aggregate를 만들어 대체하지 않는다.

## 제약과 FK 방향

| 수단 | 검증할 조건 | 한계 |
|---|---|---|
| NOT NULL/row CHECK | owner>0·version>0·지원 내부 mode/decision 종류·No-Run run_ref 없음/accepted·recorded 참조 있음 | 암호문 전체 facts/현재 Guard·동수명·clock을 증명하지 못함 |
| unique lookup | active epoch에서 같은 namespace/tag 중복 예약 금지·epoch/slot당 한 authoritative alias | epoch별 unique만으로 mixed writer 방지 불가. profile fence 필요 |
| slot→payload 자식 FK | 부모 없는 ledger/diagnostic/lookup/binding 금지. child index 필요 | LIVE slot에 ledger가 정확히 하나 존재함은 단순 FK로 역방향 증명되지 않음 |
| binding→stable control/carrier | root purge 뒤 필요한 차단/복구 참조 유지 | business root FK/cascade로 대체하지 않음. 삭제 control 수명과 함께 검증 |
| 원자 Store + 권한/수용 | slot/lookup/원장/필수 binding과 Run/Dispatch decision 동시 commit·전환/해제 완결 | generic Update/upsert·직접 SQL로 우회하지 않음 |

CHECK의 NULL 허용을 NOT NULL 대신 쓰지 않고 다른 row/현재 시각을 참조하는 CHECK로 cross-module 불변식을 구현하지 않는다.
초기 후보에는 숨은 cascade/trigger를 추가하지 않는다. 최종 적용 DB의 기존 trigger/FK/unique까지 조사하고 실제 잠금 graph로 검증한다.
근거: [PostgreSQL constraints](https://www.postgresql.org/docs/17/ddl-constraints.html).

## 조회/작업별 index 후보

| 경로 | index/검증 후보 |
|---|---|
| active key lookup | unique(epoch,owner,operation,tag), 모두 non-null. capsule 인증/exact key 확인 별도 |
| incarnation 역조회/회전 | unique(epoch,slot), slot PK. shadow/backfill은 비권위 epoch로만 |
| 삭제 closure | binding(carrier_ref,slot_incarnation,binding_id), control_ref 방향 역참조 |
| 진단 due | diagnostic(expires_at,slot_incarnation,diagnostic_id), 원 key-first mutation과 별도 후보 탐색 |
| 차단 due | binding(expiry,slot_incarnation,binding_id) WHERE expiry IS NOT NULL인 후보 |

time-dependent `now()`를 partial predicate로 두지 않는다. due index는 후보 탐색이며 현재 eligibility/lease/control을 다시 확인한다.
전체 child 목록은 bounded page다. due 시각이 바뀌거나 binding이 여러 개여도 빠짐/중복을 기존 workset/cursor와 exact incarnation으로 처리한다.
index 존재·설명용 LIMIT는 실제 planner/lock/heap 성능의 증거가 아니다. 실제 바인딩/prepared query·EXPLAIN과 경합을 검증한다.

## 삭제 순서와 work checkpoint

원장 정리: 필요한 진단/ledger payload 제거 → binding 최소화 → slot BLOCKED CAS/DB checkpoint. lookup/slot/capsule 예약은 계속 유지한다.
정당한 key 해제: 실제 payload 부재/control 확인 → 남은 scope binding/모든 epoch lookup 정리 → slot 마지막 제거 → 기존 control work의 최소 완료 receipt, 같은 실제 Tx다.
slot이 삭제된 뒤에도 필요한 작업 receipt/복구 증거는 기존 Record control/workset에 최소 보존한다. slot FK cascade로 유일한 commit 증거를 지우지 않는다.
기존 control work와 slot incarnation의 정확 결속/수명은 검증하되 새 공통 receipt queue/진행 Aggregate를 만들지 않는다. work에 key/descriptor/result를 영구 복제하지 않는다.
정확 materialization/DDL·DB history/권한/legacy migration은 [수용 gate](physical-review-and-acceptance.md)다.
