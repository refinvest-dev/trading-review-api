# ADR-0006 — Snowflake state 준비와 정상 발급 분리

상태: **Go 기술 정책 채택(2026-11-23)**. 사용자 재검토·정책 확정 요청에 따른다.
[ADR-0002](0002-durable-snowflake-allocation.md)의 Snowflake 형식·durable per-ID Tx는 유지하고
정상 Next의 자동 missing-row 초기화 부분을 대체한다. 정상 Next/오류·명시 fixture·소비자 회귀는 [격리 구현/검증](../../engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md)했다. 운영 SQL/인계 수용은 미실행이다.
제품 ID·기존 UUID/참조·public wire/hash는 변경하지 않는다.

## 문제

정책 채택 당시 Next는 node row가 없으면 (-1,0)을 INSERT한 뒤 발급했다. 이는 검증된 신규 namespace와
삭제/누락/불완전한 복원 상태를 구분하지 못한다. 항상 중복이 발생한다는 뜻은 아니지만 이전 발급 상한을
잃은 상태에서 시각 진행에만 의존해 재개하는 것은 충분한 보장이 아니다.
startup의 row 존재 검사나 일반 발급 계정의 권한 조정만으로 이 INSERT 동작과 reset/restore 조건이 해결되지는 않는다.

## 결정

| ID | 확정 정책 |
|---|---|
| SFL-P01 | NewSnowflake는 기존 signature/구성 검사·무 I/O를 유지한다. node는 0~1023의 명시 인자이며 자동/default/random node를 배정하지 않는다 |
| SFL-P02 | Next는 준비된 기존 state를 SELECT FOR UPDATE→검증→lock 후 DB clock→UPDATE→COMMIT한 뒤 ID를 반환한다. 정상 경로의 INSERT·seed·repair·DDL은 금지한다 |
| SFL-P03 | table이 있으나 node row가 없으면 ID=0과 기존 identity.ErrState. DB/권한/missing table 등 의존성 장애는 기존 ErrUnavailable. 새 public code/status는 추가하지 않는다 |
| SFL-P04 | 신규 초기화와 legacy seed는 검증한 별도 배포 준비·운영 권한으로 수행한다. 설치 시 insert-only이며 existing row에는 실패/무변경한다. 일반 UPSERT/reset은 허용하지 않는다 |
| SFL-P05 | 검증된 미사용 신규 namespace에만 최초 (-1,0)을 명시 준비할 수 있다. row 값만으로 승인된 초기화와 임의 reset을 판별했다고 보지 않는다 |
| SFL-P06 | seed 상한은 같은 epoch/node 의미가 확인된 durable state·발급 이력·미사용/외부 노출 범위를 포함한다. live row MAX(id)+1이나 빈 table 추측으로 정하지 않는다 |
| SFL-P07 | commit UNKNOWN/rollback cleanup 불확실성에는 ID=0·ErrUncertain을 우선 보존한다. 이미 사용하지 않은 발급 gap을 재사용하지 않고 업무 commit UNKNOWN과 구분한다 |
| SFL-P08 | startup/readiness·재시작은 초기화/ID 발급 경로가 아니다. state 삭제/회귀·backup/clone은 권한·audit·일관된 복구/원 writer 통제로 별도 확인한다 |

초기화/seed 작업은 일반 API/Worker와 다른 권한 경계다. 서비스는 승인된 기존 state의 조회/갱신을 사용하고
INSERT/DELETE/TRUNCATE·DDL·node 변경·seed를 정상 발급 권한으로 요구하지 않는다.
실제 role/GRANT·relation/search_path·registry·audit는 대상 DB 인계 단계에서 검증하며 이번에 migration/credential을 만들지 않는다.
table 권한을 바꾸기만 하고 현재 Next의 INSERT를 유지하는 것으로 정책을 구현했다고 하지 않는다.

## 보존과 한계

epoch 2024-01-01 UTC·41/10/12 bits·양의 int64, 같은 authority/node의 row lock 조율·READ COMMITTED·lock 후 DB clock,
범위/시각 역행/sequence 소진 오류·독립 cleanup·business Tx 밖 발급·원 receipt replay 불변식을 유지한다.
새 lease/window/block reservation·prefetch·온라인 초기화 API·seed 도구를 이 결정에 맞춰 선제 생성하지 않는다.

INSERT 제거는 **missing row의 자동 재생성**을 막는 변경이다. valid 과거 state로의 UPDATE나 backup restore를 현재 row 하나로
모두 검출할 수 있다고 주장하지 않는다. 정상 (-1,0)과 같은 값으로 reset한 경우도 값만으로 출처를 증명할 수 없다.
수정 권한/단조성 보호·history/backup/WAL·외부 발급 상한·restore/clone 격리와 활성화 승인은 별도 운영 수용이다.

## 구현 순서

첫 코드 단위에서 Next 자동 INSERT 제거·missing row 안전한 분류·기존 signature와 오류 우선 보존,
명시적 test fixture state·실제 PostgreSQL 발급/rollback·호출자 오류 계약 회귀를 구현·검증했다.
INSERT 차단 trigger 시험은 실제 제한 role/GRANT 시험이 아니며 allocator network commit-loss를 새로 주입하지 않았다.
실제 운영 initialization/seed 도구는 target/registry/상한과 실행 권한·audit 계약을 검증한 뒤 별도 구현한다.
상세 오류·초기화/seed·reset/restore 한계·미실행 수용은 [35번](../architecture/35-snowflake-allocation-lifecycle.md)을 따른다.
