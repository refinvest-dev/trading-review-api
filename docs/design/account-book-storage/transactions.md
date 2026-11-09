# Account·Book Tx·Guard·멱등·삭제 control 검토안

상태: **상세 설계 후보·production SQL 미검증**. [저장 계약](README.md),
[ADR-0001](../../adr/0001-transaction-bound-capabilities.md), [13번 잠금안](../../architecture/13-locking-publication.md)을 구체화한다.
Tx-bound capability는 채택 방향이며 아래 lock graph/저장 형태가 최종 채택됐다는 뜻은 아니다.

## 하나의 실제 DB Tx

짧은 일반 Command는 해당 작업의 작은 Tx 함수를 호출한다. 교차 삭제는 Workflow가 같은 Tx callback에서
Record와 Analysis의 공개 capability를 받는다. 조립 bridge가 같은 Runner Scope로 둘을 binding한다.
module.go/adapter만 기술 Scope를 알고 application/contract는 pgx.Tx·pool·Root Module handle을 받지 않는다.
nested/누락/종료/foreign-pool scope는 오류이며 pool fallback·독립 commit을 하지 않는다.

업무 결과 candidate는 callback에서 만들 수 있지만 최종 Result/외부 이벤트는 Runner의 commit 성공 이후에 공개한다.
callback은 같은 goroutine에서 DB 작업을 순서대로 한다. 외부 authority/Compute/Storage·ACK 전송은 DB Tx 밖이다.
rollback은 메모리 Aggregate를 되돌리지 않으므로 실패한 객체·capability/Context는 폐기한다.

## 잠금 순서 후보와 참여 행렬

| 경로 | scope/fence 후보 | 같은 Tx의 변경/판정 |
|---|---|---|
| CreateAccount | 기존 Account 없음; Member 권위 race는 별도 protocol gate | 멱등 uniqueness → Account Insert+mapping |
| CreateBook | 현재 Account fence | parent 재검증 → 멱등 claim → Book Insert+mapping |
| DeleteBook 신규 | parent Account → 대상 Book | lifecycle/current generation → 멱등·기존 scope request → count/plan·차단·Analysis·mapping |
| DeleteAccount 신규 | 대상 Account → 하위 Book을 안정된 ID 순서 | 기존 삭제 overlap 확인·대상 고정 → 전체 차단/request/Analysis·mapping |
| Publication/새 child/실제 purge | 같은 관계를 변경하는 해당 상위 scope | scope 뒤 Run/queue/result 등의 고정 순서·CAS |
| 일반 Get/List | FOR UPDATE 없음 | owner/Guard/projection·items/total 같은 statement snapshot |
| 삭제 replay/status | owner-filtered control snapshot | 기존 identity/상태 반환, 신규 scope 변경·generation 증가 없음 |

정상 write 후보는 Account→Book→하위 scope → 멱등/request 및 mutable 업무 row의 정해진 순서다.
새 request row·원본/remediation·기존 tombstone·Worker queue의 세부 순서는 **전체 conflict graph 검증 전**이다.
현재 Core CreateBook은 Account lock 후 claim, DeleteAccount/Book은 claim 후 lock이다. 그 차이만으로 실제
deadlock이 재현됐다고 단정하지 않는다. Go 포팅 때 순서를 통일할지 경로별 안전성을 증명할지 결정한다.
같은 namespace/key로 서로 다른 유효 parent를 고르는 경합도 고려한다. key를 Tx 앞에서 독립 commit해 예약하지 않는다.

Account FOR UPDATE는 같은 Account의 서로 다른 Book도 직렬화한다. 초기 보수적 후보이며 shared parent/
exclusive Book 최적화는 측정·경합 증거 뒤에 검토한다. FK 자동 lock·READ COMMITTED만으로 삭제 우선권을
보장하지 않는다. 일반 조회에 일괄 배타 lock을 추가해 문제를 숨기지 않는다.
queue는 짧은 claim Tx를 끝낸 뒤 업무 Tx에서 scope부터 다시 잡는다. SKIP LOCKED로 authoritative Guard를 건너뛰지 않는다.

## Request-time Count와 Checklist

1. 같은 scope를 바꾸는 create/publication/purge가 참여하는 fence를 확보하고 대기 후 최신 상태를 재검증한다.
2. 그 fence 아래 한 집계 statement에서 요청 시점 logical count를 계산한다.
3. 같은 Tx에서 정확한 target 계획·count provenance·generation/tombstone/request·Analysis 차단을 기록한다.
4. 후속 Worker는 고정 계획/체크포인트를 소비한다. count 재계산·TTL/취소 접수만으로 COMPLETED를 만들지 않는다.

count statement 하나만으로 다른 statement의 checklist 집합까지 고정됐다고 주장하지 않는다.
대량 하위 목록을 []Aggregate로 모두 읽지 말고 bounded capture/INSERT SELECT·영속 checkpoint 형태를 검토한다.
Core inventory는 Analysis/Reprocessing 런타임 부재 때문에 해당 count가 사실상 0이다. Go에서 모듈을 붙이면
이를 실제 scope inventory로 확장해야 한다. NormalizationRun을 AnalysisRun count로 섞지 않는다.
legacy snapshotStatus 미지정/LEGACY_PARTIAL의 0은 verified absence가 아니다.

## 멱등 claim과 rollback/UNKNOWN

owner+기존 public operationId+key, 기존 semantic fingerprint를 보존한다. claim·resource/mapping 저장은
동일 실제 business Tx에 둔다. INSERT ON CONFLICT DO NOTHING/unique fence 등의 PostgreSQL 전략은
충돌 후 잠금·payload/current policy·mapping 유효성을 검증해야 하며 단순 upsert 성공으로 처리하지 않는다.

같은 key/입력 → 같은 resource identity와 현재 허용 상태, 다른 입력 → conflict다. owner/operation을 격리한다.
committed mapping의 resourceId=NULL/잘못된 target·없어진 생성 결과는 유효 replay로 해석하지 않는다.
DB NULL을 getLong의 0 같은 값으로 소거하지 않고 불완전/손상 이력의 복구 경로를 명시한다.
pre-acceptance 오류는 resource와 claim 모두 rollback돼 같은 key retry가 가능해야 한다.

| 결과 | 복구/전파 |
|---|---|
| callback 오류·취소·panic | 독립 유한 rollback cleanup 시도, 원인/cleanup·원래 panic 보존 |
| 알려진 abort 40001/40P01 | 명시 opt-in된 replay-safe DB 단위만 새 Tx·binding·Aggregate 로드로 제한 retry |
| unique/키 payload 충돌 | replay/current Guard 검증 또는 명시 conflict. generic SQL retry 아님 |
| commit 응답 유실/40003 | UNKNOWN 유지. 취소·deadline/일반 conflict로 덮지 않음 |
| cleanup 실패·budget 소진 | 자동 DB retry 중단. 영속 상태 복구·관측 필요 |

UNKNOWN 복구는 원래 key/fingerprint와 권위 DB의 uniqueness/row fence로 이전 Tx와의 경쟁을 해소한다.
새 connection SELECT 0건은 이전 Tx rollback의 증거가 아니다. 그 Tx가 나중에 commit할 수 있다.
확인할 수 없으면 UNKNOWN을 유지하고 새 key/resource를 만들지 않는다. 취소된 request ctx나 read replica를
권위 복구 경로로 쓰지 않으며 복구 budget/관측·public 오류 mapping을 명시한다.
재시도는 개별 UPDATE만 반복하지 않는다. 외부 I/O·Snowflake 발급 Tx까지 전체 함수로 재호출하지 않는다.

## purge 뒤 삭제 replay와 mutating control 분리

**읽기 전용 replay 권장 경로**: 검증된 actor → owner/operation/key/fingerprint mapping + DeletionRequest의
불변 owner/target/scope를 같은 snapshot에서 확인 → 기존 request/current 상태 반환.
Root row의 ACTIVE나 존재는 필요조건이 아니다. 신규 claim/generation·Worker 실행·정상 resource read 허용이 없다.
이 경로는 기존 유효 mapping 조회만 하므로 "모든 command는 항상 scope lock부터" 규칙의 목적을 구분한다.
miss는 새 접수 가능성을 뜻할 뿐 확정이 아니며, 신규 경로는 write Tx에서 scope/unique를 최종 재검증한다.

**상태를 바꾸는 control 경로**는 별도다. request/보존된 scope 관계·generation/lease/plan을 확인하고
같은 conflict fence에 참여해 purge/checkpoint를 CAS한다. purge된 Book을 LoadByID로 찾을 수 있다는 가정은 금지한다.
Root가 없어도 계속 필요한 parent provenance/fence의 수명은 target plan/control metadata로 설계해야 한다.

현재 Core DeletionRequestRecord에는 Book의 parent AccountID가 독립 필드로 없다. V13 session task에는
account_id/book_id가 있지만 Session 0개인 Book에도 항상 존재하는 parent mapping이라고 할 수 없다.
**권장안**: 새 삭제 접수 시 target의 검증된 parent identity·owner·scope/generation provenance를 control record에
Root 수명과 독립적으로 보존할 필요를 검토한다. 기존 request/target plan 확장과 별도 Guard anchor 대안을 비교한다.
어느 물리 DDL도 선제 채택하지 않는다. legacy 누락 관계를 임의 owner/client parent·ID 추론으로 backfill하지 않는다.
read-only request replay에는 이 새 필드를 무조건 요구하지 않고, mutation에 필요한 증거와 구분한다.

## 원본·remediation·중첩 삭제

Core V1의 단일 scope UNIQUE만 보고 설계하면 안 된다. V14는 원본 request의
`(owner,targetType,targetId) WHERE remediation_of IS NULL` unique와 remediation_of의 partial unique를 이미 둔다.
원본 FAILED를 다시 ACTIVE로 만들거나 같은 original key를 새 remediation으로 바꾸지 않는다.
scope/generation·남은 checklist/verified absence와 새 remediation identity를 분리하는 정본 lifecycle을 보존한다.

Account 삭제와 이미 진행 중인 Book 삭제가 겹칠 때의 제어 계획은 여전히 결정이 필요하다.
권장 방향은 상위 접근 차단을 유지하고 기존 child request/checkpoint를 참조하며 같은 물리 purge를 멱등 처리하는 것이다.
다만 count가 "요청 시점에 남은 자원"인지와 이미 purge한 child의 포함 여부, 원래 request의 완료 증거/상태,
request ownership/lease·서로 다른 generation 의미를 먼저 확정해야 한다. child를 자동 COMPLETED로 만들거나
기존 count를 덮고 새 parent generation을 child generation과 동일 값으로 강제하지 않는다.

Raw-only는 Book 전체 Guard/generation 무효화가 아니다. 관련 raw/Run만 차단하고 기존 Ledger/Analysis를 보존한다.
이 제어 프로토콜과 public archive/삭제 의미는 context의 채택 정책과 맞춰야 하며 Go SQL로 제품 정책을 발명하지 않는다.

## 후속 검증

같은 실제 Tx 교차 rollback·scope 수명은 기술 Runner 증거를 활용하되 실제 command SQL/모든 writer로 다시 검증한다.
잠금 대기 관측을 사용해 삭제/생성·발행 순서를 제어하고, key 중복·다른 parent·count 중 create/purge·queue inversion·
purge 뒤 control replay·UNKNOWN의 늦은 commit을 검증한다. 상세 수용 계획과 미실행은 [인계 문서](handover.md)에 기록한다.

## T01 후속 source 대조와 writer graph

상태: **구체 권장안·미채택·새 SQL 경합 미실행**. Core source `6a4f11ca1228a803c9b1eccf334eaa2220ee3551`,
Go `00cc38ba5ce55f35a156858a59f03976a43db199`를 기준으로 한다. [제품 control/overlap 후보](https://github.com/refinvest-dev/context/blob/f16b48c4a0ff2521212465f1a382d464fad64d7c/docs/TRADING_REVIEW_DELETION_CONTROL_REVIEW_DRAFT.md)와
[Root 이후 control·count](control-and-overlap.md)를 함께 읽는다. 기존 Account/Book 실험 성공을 새 carrier·전체 경로의
검증으로 확대하지 않는다. 공통 Base Repository/UoW·workflow engine·업무/DDL은 생성하지 않는다.

| 경로 | source 관측 / Go 권장 진입 | 필요한 충돌·같은 Tx 판정 |
|---|---|---|
| CreateAccount 신규 | 기존 Account 없음. 새 identity·Account/control carrier/mapping을 원자적 저장 | 기존 scope에 대한 순서와 별도 초기화 예외. 미commit 새 ID로 다른 경로가 먼저 scope를 사용하지 못함 |
| CreateBook | Core Account lock 후 claim. Go 기존 scope는 공통 anchor→Account | 현재 parent owner/차단/상태→최종 key claim→Book/mapping |
| 삭제 신규 | Core는 claim 후 Account/Book. Go 권장안은 공통 anchor→상위/대상 scope→key/request | scope snapshot·count/보존 범위·차단/세대·Analysis 계획·mapping 원자성 |
| Normalization/Analysis admission·publication | 일부 Core publication은 Account→Book→Session을 잠금. 새 Go 전체 참여 필요 | scope→필요 하위 row→run/dispatch/staging/publication/ACK 생성의 정한 순서·최종 version/generation 검증 |
| 실제 row purge·지연 workset capture·remediation | 기존 Core는 request/lease 중심. Go 공통 anchor로 진입해 control 권한 검증 | count 집합/공유 대상·관계를 바꾸는 모든 경로와 접수 Tx가 충돌. parent 차단 중 cleanup은 허용 |
| purge queue claim | Go에서는 lease 선점만 짧은 Tx로 commit | 그 lock을 들고 scope로 올라가지 않음. capture/업무 단계는 새 Tx에서 anchor→scope→request/lease 재검증 |
| 일반 Get/List·committed replay/status | owner-filtered projection/current Guard 또는 request control snapshot | write lock/새 claim 없음. replay miss가 이전 Tx rollback 증거는 아님 |
| ACK 전송·순수 task checkpoint | 외부 ACK 전송은 Tx 밖, 자기 outbox/task lease CAS | 새 disposition 생성·공유 target 제거와 달리 무엇을 바꾸는지 분류. scope 변경 예외를 blanket 허용하지 않음 |

초기 우선안은 **공유 Account control anchor→Account→필요 Book/Session/Artifact→최종 멱등/request·업무 row**다.
anchor는 Root 수명과 독립된 공통 잠금 carrier 후보이며 [T02](control-and-overlap.md#t02-공통-control-anchor-우선안)에서
존재·수명·대안을 정리한다. 같은 종류 여러 대상은 검증된 typed identity의 안정된 순서를 사용한다. artifact_role 등
기존 순서와 FK/unique가 만드는 암묵 lock도 graph에 넣는다. 신규 Account의 초기화 예외를 기존 Account write의
key-first 우회 근거로 사용하지 않는다. 모든 실제 경로가 합류하기 전에는 deadlock-free라고 부르지 않는다.

같은 owner/op/key로 다른 유효 Account를 고르는 경우에는 요청 scope를 먼저 검증하고 key payload 불일치를
처리한다. claim lock을 잡은 뒤 역사적 다른 Account의 scope lock으로 이동하지 않는다. 여러 Account가 실제 필요한
작업은 대상 집합/잠금 순서를 먼저 정한다. 현재 범위에 없는 bulk command를 선제 추가하지 않는다.
원격 authority/Compute/Storage를 들고 있거나 그 응답을 기다리는 동안 DB Tx/fence를 유지하지 않는다.

## PostgreSQL snapshot과 멱등 claim의 두 문장

READ COMMITTED에서는 문장마다 snapshot이 달라질 수 있다. `INSERT ... ON CONFLICT DO NOTHING`이
다른 Tx의 충돌 때문에 insert하지 않았어도 같은 문장의 snapshot에서 그 row가 보인다고 가정할 수 없다.
따라서 insert와 fallback SELECT를 하나의 CTE/UNION으로 합쳐 조회 miss를 rollback으로 판정하지 않는다.
아래는 **기존 컬럼을 이용한 adapter SQL 설명 예**이며 Go Store/DDL/새 repository를 구현한 것이 아니다.

```sql
-- 공통 scope fence와 실제 business Tx 안에서 신규 claim을 시도한다.
INSERT INTO trading_idempotency
    (owner_member_id, operation_id, request_key, payload_fingerprint)
VALUES ($1, $2, $3, $4)
ON CONFLICT (owner_member_id, operation_id, request_key) DO NOTHING;

-- insert하지 못했으면 별도 문장의 fresh snapshot으로 현재 값을 읽고 검증한다.
SELECT payload_fingerprint, resource_id
FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3
FOR UPDATE;
```

재조회도 무제한 loop가 아니다. 실제 retention/delete 경합·incomplete mapping·취소/UNKNOWN·남은 예산을
구분한다. nullable resource_id를 0으로 바꾸지 않고 committed 불완전 기록을 정상 replay로 반환하지 않는다.
Core JdbcTradingIdempotencyStoreAdapter는 같은 형태의 두 문장을 쓰지만 getLong nullable 복원과 rollback/
실행 수명의 Go 검증은 별도다. read-only deletion replay가 이 Claim을 호출해 새 row를 예약하는 것은 허용하지 않는다.

count/plan의 여러 SQL이 일관되려면 그 사이 집합을 바꿀 모든 writer가 같은 fence를 잡아야 한다.
격리 수준·단일 count query·대기 후 row 재검증만으로 누락 writer의 변경까지 막았다고 주장하지 않는다.
루트 관계를 탐색한 뒤 fence를 기다렸다면 owner/parent·상태/세대를 다시 읽는다. query에서 발견하지 못한 row에
FOR UPDATE가 새 row의 phantom 방지 장벽이 된다고 가정하지 않는다.

## 실제 검증을 위한 T01 수용 계획

아래는 **미실행 계획**이다. 고정 integration PostgreSQL에서 독립 connection과 `pg_blocking_pids`/제어 barrier로
실제 대기를 관찰하고 commit 순서를 정한다. sleep만으로 경합을 증명하거나 운영 DB에 테스트 DDL을 적용하지 않는다.

| ID | 경합/실패 | 기대 assertion |
|---|---|---|
| T01-L01 | CreateBook 먼저 / DeleteAccount 먼저 | 먼저 commit된 생성은 count/범위에 포함, 삭제 먼저면 새 Book/mapping/발행 없음 |
| T01-L02 | Record/Analysis publication과 삭제 | 동일 fence·동일 Tx, 삭제 뒤 stale 결과/단독 pointer 공개 불가 |
| T01-L03 | Record 삭제 반영 뒤 Analysis 계획 저장 실패 | 차단·generation·count/범위·request·멱등 mapping 모두 rollback |
| T01-L04 | queue claim과 scope→queue 업무 경로 | claim Tx 종료 확인 후 업무 재진입·lease CAS, queue→scope 역순 보유 없음 |
| T01-L05 | 같은 key·다른 Account/payload와 동시 요청 | 같은 요청은 한 identity, 다른 payload conflict; claim 뒤 다른 parent로 올라가는 lock 없음 |
| T01-L06 | 충돌 insert 대기 뒤 fresh SELECT / 단일 CTE miss | 새 문장으로 결과 확인, NULL mapping·SELECT miss를 정상 replay/rollback 증거로 처리하지 않음 |
| T01-L07 | 누락/종료/foreign scope와 callback 취소·panic | pool fallback·독립 commit 없음, 같은 실제 Tx·유한 cleanup·원인 보존 |
| T01-L08 | commit 응답 유실과 이전 Tx의 늦은 commit | 같은 key/fingerprint·권위 uniqueness fence로 복구, 새 resource/key/SELECT miss에 의한 중복 생성 없음 |

SQL의 snapshot/lock 전제는 PostgreSQL 17 공식 [READ COMMITTED](https://www.postgresql.org/docs/17/transaction-iso.html#XACT-READ-COMMITTED)와
[명시 잠금](https://www.postgresql.org/docs/17/explicit-locking.html)을 확인했다. 실제 DB 버전/catalog·전체 writer가
이 전제를 만족하는지는 별도 인계/경합 gate다. 이 문서에서 isolation upgrade·자동 DB retry를 새로 도입하지 않는다.
