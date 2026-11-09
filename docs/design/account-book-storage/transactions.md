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
