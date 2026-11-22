# Snowflake 초기화·seed·정상 발급 계약

상태: **ADR-0006 채택 계약(2026-11-23), 정상 Next/fixture·소비자 오류/replay 격리 구현**.
[ADR-0006](../adr/0006-explicit-snowflake-state-provisioning.md)은 [ADR-0002](../adr/0002-durable-snowflake-allocation.md)의
정상 Next 자동 INSERT 부분을 대체한다. [정책 검토](../../engineering/SNOWFLAKE_LIFECYCLE_POLICY_REVIEW.md)에서 source/미실행을 확인한다.
실제 수행과 미실행 범위는 [구현 검증](../../engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md)에서 구분한다.
다른 T04 registry/물리 seed·T05 후보 전체가 채택됐다는 뜻은 아니다.

## 세 작업과 소유권

| 작업 | 입력/책임 | 허용하지 않는 동작 |
|---|---|---|
| 신규 준비 | 미사용임을 확인한 namespace/node와 authority relation·배정 근거. 별도 권한으로 최초 state 설치 | row 부재만으로 미사용 판정·기존 row 덮어쓰기 |
| 기존 ID 인계 seed | 확인한 형식/epoch/node별 발급 상한·원 writer fence·설치 승인. 별도 권한으로 상한 설치 | runtime MAX scan·MAX(id)+1·현재 시각으로 낮추기·자동 reset |
| 정상 Next | 명시 node의 기존 state·DB clock·bounded Tx. 한 ID 발급 후 durable commit | INSERT/초기화·repair·table 생성·node 선택/변경·운영 seed |

namespace는 registry/epoch·bit 의미/DB·schema·relation/node·publisher를 설명하는 운영 범위다. 새 Domain Aggregate나 DB column을 뜻하지 않는다.
같은 authority table의 같은 node는 기존 row lock으로 조율할 수 있다. 프로세스마다 새 node를 의무 배정하거나 lease를 도입하지 않는다.
Core TR 중단과 별개로 다른 Core/서비스 publisher·독립 DB/clone은 같은 lock에 참여하지 않으므로 배정/발급 범위를 확인한다.
platform/identity는 기술 발급만 소유하고 Aggregate typed ID·소유권·멱등 접수·업무 성공을 소유하지 않는다.

## 정상 호출과 constructor

```text
NewSnowflake: pool/Runner·명시 node/timeout의 구성 검사, I/O·초기화·발급 없음
Next: 짧은 Runner Tx
      → 기존 node row SELECT FOR UPDATE
      → READ COMMITTED/state 범위 검증
      → 잠금 획득 뒤 별도 DB clock_timestamp statement
      → 다음 state/ID 계산 → 정확히 한 row UPDATE
      → COMMIT 성공 뒤에만 양의 ID 반환
```

Next(ctx) (int64, error)와 NewSnowflake의 기존 signature·per-ID Tx를 유지한다.
row 존재 확인을 constructor/startup에만 두지 않고 **각 Next의 실제 잠금 조회**에서 missing state를 거절한다.
DB clock이나 state 범위가 잘못되면 임의 clamp·spin/sleep·UUID/메모리 발급·자동 다른 node 전환을 하지 않는다.
명시 준비된 (-1,0)은 최초 발급을 위한 유효 표현으로 유지한다. 이 표현이 초기화 권위나 reset 부재를 증명하지는 않는다.

ID 발급은 business Runner 밖이다. 같은 node 객체를 process 조립에서 공유할 수 있고 같은 authority의 다른 instance도 row로 조율한다.
원 receipt replay에 새 ID를 요구하지 않는다. 후보 ID를 발급한 뒤 생성 경합에서 지거나 업무 rollback되면 gap을 남기며 재사용하지 않는다.
startup/readiness는 Next를 호출하거나 state를 삽입/seed하지 않는다. 상태 조회가 곧 모든 seed/restore 안전성 검증인 것도 아니다.

## 오류·반환 계약

| 조건 | allocator 결과/처리 |
|---|---|
| table은 정상이나 해당 node row 없음 | `0, identity.ErrState`. 새로운 row 생성/발급 없음 |
| state 값 불법·UPDATE 정확히 1건 조건 불충족 | `0, identity.ErrState`. Tx rollback/정리 |
| table 부재·DB 연결/권한/driver 장애·foreign pool binding | `0, identity.ErrUnavailable` 등 기존 안전한 분류. raw SQL/driver/credential 원문 숨김 |
| clock 역행/범위 밖·sequence 소진 | `0, ErrClock/ErrSequenceExhausted`. 기존 bounded 실패 보존 |
| 구성 오류·중첩/closed scope·취소/deadline | 기존 명시 오류. 부분 ID 반환 없음 |
| commit UNKNOWN 또는 rollback cleanup 불확실성 | `0, ErrUncertain`. 일반 취소·ErrState보다 기존 불확실성 우선 |

missing row는 저장/배포 준비 문제이며 client가 잘못된 Domain ID를 보냈다는 뜻이 아니다.
0을 Domain 생성자에 넘겨 입력 오류로 바꾸거나 공개 새 오류 code/status를 추가하지 않는다.
Account/Book/Import의 NextID 함수 주입은 유지하되 모듈 조립의 준비 오류 경계에서 기존 operation의 Unavailable로 해석한다.
취소/deadline과 원 receipt 복구는 각 기존 contract를 따른다. Account/Book/Import 조립은 ID 준비의 private/불확실 오류를
기존 Unavailable로 변환하고 오류와 함께 받은 partial ID도 폐기한다. 소비자별 회귀는 구현 검증 보고서에 연결한다.

ErrUncertain은 **allocator Tx의 결과 불확실성**이다. 그것만으로 아직 시작하지 않은 업무 Tx를 OutcomeUnknown으로 표시하지 않는다.
이미 발급됐을 가능성이 있는 ID를 추측해 반환하거나 새 key/ID로 업무 성공을 복구했다고 하지 않는다.
Import의 준비 실패 후 bounded 원 fence replay-only·clean miss rollback은 유지한다. 업무 Tx commit UNKNOWN은 기존 원 key/영속 상태로 별도 복구한다.

## 신규 준비·seed의 확정 규칙

1. 초기화/seed는 별도 권한·audit·원 writer 통제가 있는 배포 준비 작업이다. API/Worker의 생성·재시작·probe에서 실행하지 않는다.
2. 최초 설치는 **insert-only**다. 해당 row가 이미 있으면 동일 값이어도 자동 성공/덮어쓰기/reset하지 않고 무변경으로 중단해 기존 설치를 확인한다.
   실제 도구의 재실행 UX/오류 이름은 추후 도구 계약에서 정한다. 새로운 public 초기화 API/범용 UPSERT를 만들지 않는다.
3. (-1,0)은 기존 ID/다른 publisher의 이력이 없음을 확인한 신규 범위에만 설치한다. node 번호가 비어 있거나 table이 비었다는 사실만으로 판단하지 않는다.
4. 기존 형식이 입증된 같은 epoch/node의 상한은 millisecond offset/sequence 순서로 비교한다. 원 ID·UUID/참조는 변환/재발급하지 않는다.
5. durable allocator state·발급됐지만 미사용인 ID·삭제 데이터/외부 전달·UNKNOWN 발급 가능 범위까지 포함한 입증 가능한 상한을 사용한다.
   보수적 상한을 쓸 경우 그 근거/범위를 audit에 남긴다. 근거를 확보하지 못하면 활성화하지 않는다.
6. seed가 DB clock보다 앞서 있으면 발급값/시계를 낮추거나 무시하지 않는다. 준비 단계에서 확인하고 clock/권위 조건이 충족되기 전 발급 재개를 보류한다.
7. 기존 정상 state는 검증 후 재사용한다. 이미 있는 row의 상한 교정·복원/reset은 최초 seed 명령으로 덮어쓰지 않고 원 writer 차단·expected state/audit를 갖춘 별도 유지보수 절차로 다룬다.

위는 준비/권한 규칙의 채택이며 seed 계산 도구·관리 command·운영 SQL이 완성됐다는 뜻은 아니다.
실제 schema/history·role/GRANT·registry·배포 도구의 사용자·정확한 metadata 보관을 해당 실행 전에 확정/검증한다.
서비스의 state 권한은 필요한 SELECT/UPDATE로 제한하는 방향이다. Next에 INSERT를 둔 채 INSERT 권한만 제거하면
기존 row가 있어도 정상 발급이 실패할 수 있으므로 **코드 분리와 권한 분리를 함께** 적용한다.

## 삭제·reset·복원에 대한 보장 한계

| 상황 | 정상 Next로 할 수 있는 것 / 별도 조건 |
|---|---|
| node row 삭제/누락 | 다음 잠금 조회에서 ErrState, 자동 재생성 없음. 이전에 commit한 ID를 취소하거나 재사용하지 않음 |
| 불법 state로 변경 | 범위/불변식 검사로 거절. 일반 수정 권한/audit도 별도 필요 |
| 유효한 과거 값·(-1,0)으로 reset | 현재 값만으로 이전 발급 이력과 구분 불가. 권한·단조성 보호/감사·발급 상한 확인 필요 |
| 오래된 backup/allocator metadata 복원 | data/state·WAL·외부 발급 이력·registry·원 writer 차단을 함께 검증. 첫 row/clock 검사만으로 안전 판정 금지 |
| clone·독립 authority 기동 | 같은 node 숫자라도 원 writer와 lock을 공유하지 않음. 검증 전 쓰기 격리, 별도 배정/인계 승인 필요 |

INSERT 제거와 row lock이 모든 reset/restore 공격·사고를 검출한다고 주장하지 않는다.
DB shape CHECK도 유효한 값으로의 회귀를 자동 금지하는 것은 아니다. 새 trigger/history table·lease/epoch 형식 변경은 이번에 채택/설치하지 않는다.
실제 복원 시 이미 외부로 노출된 ID나 미사용 발급 범위를 잃었을 가능성도 확인하며, 검증 전에 발급을 재개하지 않는다.

## 구현 범위·수용 계획

첫 코드 단위에서 platform/identity의 정상 Next INSERT 제거·NoRows→ErrState·기존 오류 우선 보존,
명시적 test state 준비와 Account/Book/Import translation·회귀를 구현했다. 운영 대상 DB DDL·seed·관리 API/CLI·env/HTTP/runtime 연결은 제외한다.
임시 schema fixture는 검증한 신규 상태 또는 명시 seed를 테스트 setup에서 준비한다. generator helper나 production constructor가 몰래 준비하지 않는다.

| ID | 수용 기준(실제 실행/잔여 범위는 검증 보고서 참조) |
|---|---|
| SFL-A01 | table 존재/node 부재에 ID=0·ErrState, 다른 connection에서 row 미생성 확인 |
| SFL-A02 | 명시 (-1,0)/검증된 seed에서 발급·다른 connection의 commit 상태·재시작·같은/다른 node 동시 발급 회귀 |
| SFL-A03 | state 삭제 뒤 다음 호출 거절, 생성자/probe의 암묵 초기화 없음. reset 검출 범위를 확대 해석하지 않음 |
| SFL-A04 | clock 역행/범위·sequence 소진·nested/closed/foreign·취소/deadline·row lock 대기·정리와 ID=0 |
| SFL-A05 | 준비된 row의 UPDATE를 실제로 수행한 뒤 commit 단계 실패→ID=0·원 state rollback. missing row에서 일찍 실패한 것을 commit 시험으로 세지 않음 |
| SFL-A06 | commit UNKNOWN/cleanup 불확실성의 기존 오류 우선·raw 원인 비노출. 실제 network commit 장애와 unit 분류 시험 구분 |
| SFL-A07 | state SELECT/UPDATE 권한의 정상 발급·INSERT 없는 query 경로, fixture 초기화와 runtime 권한 분리. 실제 운영 role 적용은 별도 |
| SFL-A08 | Account/Book/Import ID 오류는 부분 생성/공개 입력 오류·업무 UNKNOWN으로 잘못 분류하지 않음. 원 receipt/불필요한 Next 미호출 회귀 |

최초 deferred FK 시험의 INSERT 의존을 제거했다. 명시 준비한 row의 **deferred AFTER UPDATE trigger**가 commit 단계에서 실패하고
원 state가 rollback되는 것을 다른 connection으로 확인했다. test-only sequence의 is_called로 실제 commit 단계 도달을 관찰한다.
이 sequence/trigger는 production에 추가하지 않았다. INSERT 차단 시험은 정상 경로의 INSERT 부재 증거이며 실제 제한 role/GRANT 수용을 대신하지 않는다.
SFL-A06의 오류 우선순위/Runner 회귀와 실제 allocator network commit-loss 주입도 구분한다.
실제 초기화/seed 도구의 중복 설치·권한/원 writer 경합·restore·legacy 상한 수용은 그 후속 운영/도구 단위에서 실행한다.
