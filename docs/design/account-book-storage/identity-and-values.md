# T04/T05: ID 발급·seed·metadata·Unicode·timezone

상태: **T04 중 정상 Next/명시 준비 분리는 [ADR-0006](../../adr/0006-explicit-snowflake-state-provisioning.md)으로 채택·코드 미반영**. 나머지 T04 registry/물리 seed·T05는 상세 권장안·미채택·운영/새 업무 SQL 미검증이다. [제품 값 후보](https://github.com/refinvest-dev/context/blob/affcdbc667cf3d5720a9495627bb3e921b0b7f64/docs/TRADING_REVIEW_ACCOUNT_BOOK_VALUE_REVIEW_DRAFT.md),
[실행한 로컬 비교](../../../engineering/ACCOUNT_BOOK_MODEL_VERIFICATION.md#t04t05-값-표현의-로컬-비교-증거),
[ADR-0002](../../adr/0002-durable-snowflake-allocation.md)를 연결한다. Source는 Core `6a4f11ca1228a803c9b1eccf334eaa2220ee3551`,
Go `70eb89c7c88bf4880cf3366302f9d0a0e16a6f70`다. 아래 seed/수명 요구는 실제 DB에서 실행한 결과가 아니다.

## T04: 발급 알고리즘과 권위 범위

기존 Snowflake 선택은 유지한다. timestamp 41/node 10/sequence 12, epoch 2024-01-01 UTC의 양의 int64이며
Root typed ID 변환은 경계에서 하고 Domain에 생성 알고리즘/DB를 넣지 않는다. legacy UUID/참조를 바꾸지 않는다.
Core local generator는 메모리/@Synchronized이고 Go는 node row에 per-ID 짧은 Tx를 commit한 뒤 반환한다.
같은 숫자 node라도 Core/다른 DB·schema의 독립 generator는 Go row lock에 참여하지 않는다.

| 경계 | 현재 구현/권장 조건 |
|---|---|
| API/Worker registry | 같은 authority table을 공유하면 같은 node row로 조율 가능. Core의 다른 publisher·독립 authority와 충돌하지 않는 배정 증거 필요 |
| DB/schema | 물리 DB 이름뿐 아니라 unqualified table을 해석하는 trusted search_path/동일 relation·primary/권한 확인. 다른 schema table이면 하나의 authority가 아님 |
| clock/sequence | lock 뒤 DB clock 사용·역행/범위/4096개 소진은 ID 없이 오류. Core의 spin wait를 복제하지 않고 bounded 실패/복구 검토. bit capacity는 SLO가 아님 |
| business Tx | 인증/입력·가능한 committed replay 조회 뒤 후보 ID는 business Tx 밖 발급. 최종 scope/claim·저장은 하나의 업무 Tx. race로 남는 ID gap은 재사용하지 않음 |
| UNKNOWN | ID=0+ErrUncertain을 보존. 0을 Domain ID로 넘겨 client 400으로 만들거나 불명 발급 ID를 추측/재사용하지 않음. 업무 commit UNKNOWN과 구분 |

권위의 범위는 registry·epoch/bit 의미·DB/relation/node·publisher의 조합으로 확인한다. Core Trading Review가
중단돼도 Member 등 Core의 다른 ID publisher는 별도로 봐야 한다. 다른 table이라는 이유만으로 안전을 선언하지 않는다.
기술 allocator는 Domain ID 업무 의미·global routing·생성 성공·권한을 소유하지 않는다. 필요 시 소비자별 작은 함수/port로 주입한다.

## T04: node row 초기화와 seed/복구

현재 Next는 table을 만들지 않지만 **missing node row에는 INSERT(-1,0)** 한다. missing schema의 실패와
legacy state 누락의 자동 초기화를 혼동하지 않는다. ADR의 "검증된 신규 namespace에서만 초기화" 운영 gate가
현 코드에 runtime 모드/registry 검증으로 이미 강제돼 있는 것은 아니다.

**검증된 준비와 정상 발급 분리**는 [35번 계약](../../architecture/35-snowflake-allocation-lifecycle.md)으로 확정했다. 정상 Next는 기존 row만 발급하고 missing row에는 ErrState를 반환한다. 최초 설치/seed는 별도 권한의 insert-only이며 이미 있는 state는 덮어쓰지 않는다. 현재 매번 INSERT하는 코드에 권한만 조정하면 충분하지 않다. 유효 과거 state reset/restore는 값만으로 검출할 수 없으며 실제 권한·상한·복구 수용이 남아 있다. 운영 도구/API/DDL은 후속 범위다.
이 문서는 allocator를 수정하거나 새 seed script/migration·config/credential을 생성하지 않는다.

| 준비 증거 | 필요한 판정 |
|---|---|
| namespace/식별자 inventory | 인계 bigint·참조·다른 publisher가 발급한 ID의 실제 형식·epoch/node 분포. ID 의미가 검증되지 않은 값을 임의 decode/재발급하지 않음 |
| node별 high-water | millis/sequence를 검증된 범위 안에서 비교. live resource MAX만이 아니라 durable state·이미 발급된 미사용 값/외부 노출 이력을 포함 |
| 후보 seed | node별 상한 또는 입증된 보수적 상한 전략. 무조건 MAX(id)+1/단일 node 해석·빈 state 적용 금지. DB clock보다 앞선 high-water도 준비 gate |
| restore/clone | 원 writer 차단·일관된 data/state backup·WAL/외부 발급·registry와 clone 활성화 확인. business row만 되돌려 ID 재사용하지 않음 |
| runtime/권한 | seed operator와 발급 권한·reset/delete 통제·잘못된 node/검색 경로·누락 state를 실제 검증 |

순수 allocator 3개 테스트는 기존 vector/경계·에러 우선·구성만 확인했다. 새 row 누락 정책·실제 legacy seed·
복구/네트워크 장애/운영 throughput/멀티 authority 중복은 그 결과로 증명하지 않는다. per-ID durable 구현을 첫 후보로
유지하되 SLO가 입증되기 전 prefetch/block reservation·새 background coordinator로 최적화하지 않는다.

CreateBook 후속 범위에서는 아래 parent-child metadata 시각 비교만 [제거·회귀 검증](../../../engineering/BOOK_CREATION_VERIFICATION.md)했다. 이 변경은 T05 전체 pin/wire 정책이나 운영 ID 조건의 채택이 아니다.

## T05: metadata pin과 복원

새 command metadata는 Core helper에 맞는 microsecond 반올림 후 pin하는 우선안이다. 로컬 8개 입력에서
Time.Round(Microsecond)가 Core plusNanos(500)/truncatedTo(MICROS)와 같았다. 실제 column typemod·pgx/JDBC·
처음 응답/DB/replay 일치는 따로 검증한다. Round(0)은 정밀도 보정이 아니며 기존 Domain은 nanos를 보존한다.

| 경계 | 책임 |
|---|---|
| Application | 주입된 clock에서 새 metadata를 얻고 승인된 range/precision으로 pin하여 Domain에 전달. DB-only retry에서 임의 재선택하지 않음 |
| Domain New/행동 | 이미 고정된 값·자기 시간 불변식 검증. time.Now/DB precision/driver를 알지 않음 |
| Store/mapper/HTTP | pinned 값과 실제 저장·응답 계약을 일치. DB authoritative 결과를 반환하는 대안도 명시적으로 비교 |
| Restore | 저장된 instant/이력 보존. 기존 createdAt 재반올림·zero/default 복구·source/hash/deadline 일괄 정규화 없음 |

검토 당시 Go Book.New의 now<parent.createdAt 조건은 Core/정본의 필수 불변식으로 확인되지 않았다. raw parent .123456700,
child .123456900이더라도 parent 저장 .123457보다 child가 앞인 정밀도 반례를 관측했다. cross-host skew도 별도다.
기존 제거 권장안을 유지하며 자기 Aggregate updatedAt>=createdAt은 유지한다. 임의 max/clamp로 시간을 합성하지 않는다.
wire 범위 끝의 microsecond carry가 year 10000을 만들면 MarshalJSON이 실패하므로 표현 범위/overflow를 검증한다.
이는 과거 metadata·거래 source timestamp·Compute hash나 lease clock을 바꾸는 규칙이 아니다.

## T05: Unicode와 JSON codec의 역할

이름의 Go rule은 유효 UTF-8·NUL 없음·rune 1~100이다. Core DTO @NotEmpty/@Size·Domain length는 UTF-16
경계가 있으므로 Core proxy/validation까지 같은 후보 의미를 리뷰한다. 표준 식 비교에서 emoji51/100·NUL의
허용이 달랐다. Byte 수·grapheme 수로 바꾸지 않고 trim/NFC/NFD를 추가하지 않는다.

현재 encoding/json의 permissive 대체 때문에 domain Validate만으로 원 입력 encoding을 증명할 수 없다.
최초 public Core parse부터 내부 Go parse까지 손상 Unicode를 거절해야 하며, ASCII surrogate escape는
raw UTF-8 체크만으로 검출되지 않는다. DisallowUnknownFields/json.Valid·decode 뒤 U+FFFD 금지나 regex 필터로
이를 해결했다고 하지 않는다. 정상 U+FFFD·literal escape·올바른 pair를 보존하는 strict codec 후보를 실제 경계에서 검증한다.
신규 입력은 승인 입력 오류, 저장 값 복원 문제는 저장/호환성 오류로 분류하며 새 BaseValidator/공통 error class는 만들지 않는다.

## T05: timezone catalog와 legacy 소비 경로

frozen Go catalog 598개/hash는 SDK와 --check로 일치했다. 로컬 JDK 604/Compute 598과 비교했으며,
Go/Compute 이름 집합은 같지만 JDK-only SystemV/* 13개·Go-only 7개가 있다. 로컬 Python TZPATH=[]/tzdata 2026.3은
deployment의 실제 규칙 버전 증거가 아니다. Go는 이름만 검증하고 Compute는 ZoneInfo 규칙을 사용한다.
고정 catalog를 첫 기준으로 유지하되 새 allowlist·alias·intersection/확장·historical rule/VersionSet은 제품 리뷰로 확정한다.

현재 Book.New/Restore의 고정 catalog 검사와 ownerquery의 nonempty 문자열 projection은 다르다. Reader가
legacy 이름을 원문으로 보여 준다고 그 이름으로 새 admission/계산이 가능하다는 뜻은 아니다. 반대로 unsupported
legacy 값을 이유로 모든 metadata query가 실패한다고 단정하지 않는다. Store 복원과 계산 호환성은 별도 gate다.
RestoreUnchecked·UTC fallback·alias/immutable reviewTimezone/input hash의 조용한 재작성은 허용하지 않는다.
catalog update는 명시한 SDK와 script --check/hash·이름 delta·실제 저장값을 함께 검토한다. CI가 자동으로 모든
호환성을 증명하는 경로가 이미 구축됐다고 하지 않는다.

## 미실행 기술 수용 계획

아래는 새 **미실행 계획**이며 로컬 stdlib 관측/순수 테스트와 다르다. 실제 identity/state/DB 환경·허용 정책을 먼저 확정한다.

| ID | 검증할 조건 | 기대 assertion |
|---|---|---|
| T04-ID01 | registry·Core/Go·동일 node/독립 DB/schema | 권위/namespace 충돌 검출, 같은 physical DB/서로 다른 table만으로 안전 처리하지 않음 |
| T04-ID02 | missing/reset node·잘못된 node·신규 namespace | 검증된 초기화와 정상 발급 구분, legacy/reserved state의 silent reset 없음 |
| T04-ID03 | legacy live/state/미사용 발급 high-water와 clock | 일관된 후보 seed·원 ID/FK 보존, MAX+1/clock 역행 우회 없음 |
| T04-ID04 | backup/restore·clone·원 writer 생존 | 활성화 fence·state/data/외부 발급 범위 확인, 중복 발급·자동 재사용 없음 |
| T04-ID05 | replay/동시 claim·발급 UNKNOWN·업무 rollback | ID gap 보존·잘못된 0/새 key fallback 없음, allocator와 business 결과 분리 |
| T04-ID06 | 목표 load·node hotspot·timeout/DB 장애 | 실제 SLO/복구 측정, bit capacity를 처리량 증거로 사용하지 않음 |
| T05-V01 | 새 clock metadata→Domain→driver/DB→HTTP/replay | 승인 precision/range·carry 일치, retry pin/저장 history 보존 |
| T05-V02 | parent precision/skew·자기 update 시간 | 불필요 parent 비교 제거 검토와 own invariant 유지, 임의 clamp 없음 |
| T05-V03 | UTF-16/rune/byte/grapheme·Core DTO·DB | 승인 이름 길이 의미 일치·raw Unicode/공백 보존 |
| T05-V04 | malformed byte/surrogate와 valid pair/U+FFFD/literal | 최초 strict ingress에서 손상만 거절, decode 후 대체/regex 우회 없음 |
| T05-V05 | JDK-only/Go-only alias·legacy projection/Restore | read/write/계산 경로를 구분, silent UTC·alias 변환 없음 |
| T05-V06 | 실제 Compute 규칙·DST/입력 pin·catalog update | 동일 이름과 계산 재현성 구분·승인된 version/hash 보존, 자동 SDK 확대 없음 |

다음은 E01/E02의 실제 target history/catalog·data/ID inventory·권한·backup/복구·Core 비활성화/인계 증거다.
현재 phase는 설계 검토다. 다음 read-only 환경 조사와 실제 seed/DDL 적용·업무 구현 전환의 범위를 구분한다.
