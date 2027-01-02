# ADR-0002: PostgreSQL 상태를 먼저 확정하는 Snowflake 발급

상태: Go 첫 쓰기 기반의 구현 방향·격리 검증. **2026-11-23 [ADR-0006](0006-explicit-snowflake-state-provisioning.md)에서 정상 Next의 자동 INSERT를 금지하고 명시 준비/발급 분리를 채택했다. 정상 Next의 자동 INSERT 제거·missing ErrState는 [격리 구현/검증](../../engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md)했다.** 운영 node 배정·legacy seed·schema 인계·runtime 연결은 보류한다.
제품 ID 결정은 [21번](../architecture/21-coding-conventions.md#aggregate-id-snowflake)을 유지한다.

## 결정

Core와 같은 epoch 2024-01-01 UTC, timestamp 41 bits/node 10 bits/sequence 12 bits의 양의 int64를 사용한다.
Domain은 자기 typed ID만 소유한다. [platform allocator](../../internal/platform/identity/snowflake.go)는
현재 PostgreSQL의 node별 마지막 millisecond offset/sequence를 권위로 삼고 한 ID마다 짧은 Tx를 commit한 뒤 반환한다.

아래는 **최초 구현의 과거 기록**이다. 현재 Next는 ADR-0006에 따라 INSERT 없이 기존 row의 SELECT FOR UPDATE부터 시작하며 missing row에는 ID=0·ErrState를 반환한다.

```text
Runner 시작 → node row INSERT ON CONFLICT DO NOTHING → SELECT FOR UPDATE
→ 잠금 획득 뒤 DB clock_timestamp()의 milliseconds 확인
→ 범위/역행/sequence 검증 → high-water 상태 UPDATE → COMMIT → ID 반환
```

프로세스 메모리에만 lastTimestamp를 두면 재시작·같은 node 중복 설정에서 충돌할 수 있다.
bounded durable state를 선택하고 초기 구현은 per-ID DB 왕복 비용을 수용한다. process lease·시간 window·
block reservation·background prefetch를 추가하지 않는다. 처리량/SLO는 미측정이며 향후 최적화는 별도 증거/ADR로 검토한다.

## 동시성·clock·트랜잭션

- 동일 authority table/DB를 사용하는 같은 node의 인스턴스들은 하나의 row lock으로 조율한다.
  서로 다른 메모리 generator처럼 독립 발급하지 않는다. process 내 동일 node 객체는 조립에서 공유하는 것이 기본이다.
- node는 0~1023 범위의 명시 인자다. 자동 node 0/default/random 할당은 없다. 다른 node는 ID bits로 분리한다.
- READ COMMITTED Runner와 같은 pool을 요구한다. DB 시각은 lock 뒤 별도 statement로 측정한다.
  transaction_timestamp()를 사용해 잠금 대기 전 시각을 재사용하지 않는다.
- 시계 역행·epoch 전/41-bit 범위 밖·현재 millisecond 4096개 소진은 ID 없이 오류다. spin·sleep·UUID fallback·자동 retry는 없다.
- 호출 Context와 명시 allocator timeout으로 pool/lock/SQL/commit을 제한한다. Runner가 독립된 cleanup budget으로 정리한다.
- callback 안의 ID는 외부에 공개하지 않는다. commit 오류/취소면 반환 ID=0이다. UNKNOWN/cleanup 실패는 ErrUncertain이
  일반 cancellation보다 우선하며 raw SQL/driver/credential 원인은 노출하지 않는다. 이 분류와 실제 commit-failure 검증 범위를 구분한다.
- ID 발급은 business Tx **밖**에서 한다. Runner marker를 유지한 중첩 호출은 ErrNested다.
  Account/Book 생성 Tx와 allocator Tx를 하나의 원자 작업으로 묶지 않는다. 사용되지 않은 ID의 gap은 정상이며 재사용하지 않는다.
- durable 멱등성은 creation Use Case 책임이다. replay에 불필요한 새 ID를 만들지 않도록 조회/최종 claim 흐름을 설계하고,
  경합으로 사용하지 않은 ID는 버린다. ID만으로 업무 접수 성공·사용자 권한을 판단하지 않는다.

## 저장 형태와 적용 gate

아래 형태는 처음에 격리 fixture에서만 썼다. 2027-01-02부터 [platform 0001](../../migrations/platform/0001_snowflake_nodes.sql)이 같은 표를 만든다.
적용한 환경은 없고 node 행도 넣지 않으며, 아래 gate는 그대로 남아 있다.

```sql
CREATE TABLE trading_review_snowflake_nodes (
    node_id smallint PRIMARY KEY CHECK (node_id BETWEEN 0 AND 1023),
    last_millisecond bigint NOT NULL CHECK (last_millisecond BETWEEN -1 AND 2199023255551),
    sequence integer NOT NULL CHECK (sequence BETWEEN 0 AND 4095),
    CHECK (last_millisecond >= 0 OR sequence = 0)
);
```

이는 Go 공통 기술 metadata다. Member/Compute table을 인계하거나 workflow Aggregate를 추가하지 않는다.
table 생성은 allocator가 하지 않는다. 검증된 schema/history와 권한을 갖춘 배포 migration에서 별도 적용해야 한다.
이 commit은 public/실제 인계 DB에 DDL을 실행하거나 cmd/bootstrap에 allocator를 연결하지 않았다.

운영 연결 전에 반드시 다음을 검증한다.

1. node 배정/권위 DB·schema/table의 단일성 및 Core·다른 서비스의 독립 local generator와 충돌하지 않는 registry.
   서로 다른 DB나 legacy Core local generator는 이 table의 lock에 참여하지 않는다. 같은 숫자의 node라고 안전한 것이 아니다.
2. 기존 Go 인계 대상 bigint ID의 node/timestamp/sequence 조사와 high-water seed. 빈 state row를 기존 데이터에
   곧바로 도입해도 안전하다고 가정하지 않는다. 최초 (-1,0)은 검증된 신규 namespace의 명시 준비에서만 허용한다. 정상 Next의 자동 생성은 ADR-0006에 따라 제거했다. 명시 준비/seed 도구는 미구현이다.
3. state row의 reset/delete 방지·DB primary 접근·권한·backup/restore 범위. 데이터보다 오래된 allocator metadata만
   복구해 ID를 재사용하지 않는다. Core TradingReview 중단 전제와 rollback 호환성을 유지한다.
4. 실제 timeout/부하·운영 장애·UNKNOWN 재조회의 정책. Context 취소 후 ID가 사용되지 않는 경우와 업무 접수를 구분한다.
5. LedgerRevision/NormalizationRun의 기존 UUID·wire/hash/FK/lineage는 별도 보존/전환 검증. 일괄 cast나 재발급 금지.

이 gate 전에는 공개 생성 API/Worker를 활성화하지 않는다. [ADR-0001](0001-transaction-bound-capabilities.md),
[DB 인계](../../engineering/DATABASE_HANDOVER.md), [검증 보고서](../../engineering/ACCOUNT_BOOK_MODEL_VERIFICATION.md)를 함께 읽는다.

## T04 후속 source 확인: 초기화 gate와 현재 구현

정상 `Next`는 기존 node row를 잠금 조회하고 없으면 ID=0·ErrState를 반환한다. 자동 INSERT는 제거했다.
missing table/권한 장애는 ErrUnavailable이며 missing node row와 구분한다. 신규 namespace 승인·registry/legacy 상한을
현재 row 값만으로 자동 검증하는 기능은 추가하지 않았다.

초기화/seed와 정상 발급 분리는 [ADR-0006](0006-explicit-snowflake-state-provisioning.md)·[35번 계약](../architecture/35-snowflake-allocation-lifecycle.md)을 따른다.
[격리 검증](../../engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md)에서 준비된 row의 UPDATE 뒤 실제 commit 실패/rollback과
소비자 오류·원 receipt replay를 확인했다. per-ID Tx·Snowflake 형식·runtime 활성화 범위는 바꾸지 않았다.
[T04 상세](../design/account-book-storage/identity-and-values.md)의 node별 고수위·미사용 발급 범위·backup/WAL·원 writer fence,
실제 권한/SLO/장애 수용은 여전히 gate다. 유효 과거 state로의 reset/restore를 row 하나로 검출할 수 있다고 보지 않는다.
