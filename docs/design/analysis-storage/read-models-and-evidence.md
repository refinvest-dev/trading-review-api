# Analysis Reader·snapshot·근거 페이지

상태: [저장 설계](README.md)의 기술 우선안. current API와 Context AP02~04·versioned read DRAFT의 적용 범위를 구분한다.
새 draft의 role/reason·typed wrapper를 기존 handler에 부분 적용하지 않는다. Query는 Compute poll·새 Run/Dispatch·grant 갱신을 실행하지 않는다.

## Reader projection과 현재 권위

| 조회 | Analysis Reader | Record 공개 contract | 한 응답의 일관성 |
|---|---|---|---|
| 상태/Run list | exact Run/Book/Revision·4상태/pins·상태별 필수값 | current parent/data Guard | parent/visibility·상태/전체 count/items |
| Review/Metric | published result·원 typed Metric/metricHash·Run/result/evidence binding | 같은 Revision의 full quality/capability·lineage 근거 | 원 result 전체 binding·projection·현재 접근 |
| Unit page/detail | result-bound selection/classification·distinct IDs/order | exact Revision membership·immutable unit facts | selected set/total/page/Record 완전 대응 |
| membership page | metric/role/reason의 exact memberships | 필요 source 참조/현재 Guard | membership total·원 selection/order |
| allocation/direct page | selection의 원 allocation/record IDs·membership provenance | 해당 Revision의 완전 allocation/record/masked snapshot chain | bundle 비분리·독립 total·정확한 source |

정상 조회는 owner·current Member authority/Record Guard·published visibility를 확인한다. foreign/absent·owned 삭제·미공개/미완료·
저장 integrity/의존성 장애를 승인한 의미로 구분한다. 없는 parent를 빈 목록으로 성공시키지 않는다.
Run/Result/Revision/hash를 모두 bind하고 불일치·누락을 다른 latest·0/빈 배열·skip으로 보정하지 않는다.
COMPLETED에는 result descriptor와 hashes/stamp가 존재해야 한다. nullable classification은 outcome UNAVAILABLE과 다르다.

## 한 응답의 snapshot 우선안

READ COMMITTED의 여러 SELECT가 같은 snapshot을 공유하지 않는다.
[PostgreSQL 17 isolation 문서](https://www.postgresql.org/docs/17/transaction-iso.html)에서 이 동작을 확인했다.
모듈 내부에서 한 statement로 parent·header·items/total을 투영할 수 있으면 그 경로를 우선한다.
범위 밖 page도 정확 total을 반환해야 하므로 items 행이 없으면 total까지 사라지는 단순 window-count 구현은 피한다.
한 statement로 만들기 위해 Analysis SQL에 Record 소유 테이블 join을 추가하지 않는다.
Analysis projection의 단일 statement가 Record Guard 확인을 대체하지는 않는다. 교차 응답은 아래 같은-scope read callback 안에서 구성한다.

여러 공개 모듈 능력을 조합하는 DB-only bounded 조회는 **같은 실제 짧은 Tx의 parent shared lock**을 보수적 후보로 둔다.
Record가 Account→Book을 명시 순서로 공유 잠금하고 current data Guard/parent를 확인한 뒤 Analysis selection과 Record exact batch를
그 scope에 bind한다. 별도 pool SELECT를 섞거나 조회 중 잠금 모드를 쓰기용으로 승격하지 않는다.
응답에 관여하는 모든 변경/삭제/물리 purge writer가 같은 parent에 충돌하는 배타 잠금을 선점해야 count/visibility/facts가 안정된다.
그 전제를 만족하지 않는다면 이 방식의 일관성은 성립하지 않으며 statement/명시 snapshot 설계를 다시 검토한다.

[PostgreSQL 17 row lock 문서](https://www.postgresql.org/docs/17/explicit-locking.html)에 따르면 FOR SHARE와 FOR KEY SHARE의
경합 범위가 다르다. lifecycle/status 변경까지 막아야 하는 이 후보를 약한 key-share로 임의 치환하지 않는다.
이는 업무 write 없는 Reader capability이며 DB READ ONLY option을 설정한 기존 구현이라는 뜻이 아니다.
공유 lock은 삭제 commit/Worker를 지연할 수 있다. bounded DB 작업 후 즉시 종료하고 실제 lock wait/부하·취소를 검증한다.
이미 시작된 조회/응답 철회 정책을 바꾸지 않으며 새 조회가 삭제 commit 뒤 권위를 얻는 일은 막아야 한다.

REPEATABLE READ는 한 Tx의 view 대안이지만 current Guard·삭제 경쟁·serialization retry/lock wait까지 자동 해결하지 않는다.
긴 read Tx/전역 isolation 변경을 기본으로 채택하지 않는다. Runner는 현재 READ COMMITTED 기본·명시 isolation option의 기술 구현만 있다.
이 문서의 composite Reader bridge·shared lock SQL이 이미 구현됐다고 주장하지 않는다.

원 근거/큰 immutable 결과가 Object Storage에 있으면 위 DB lock을 잡은 채 외부 read/serializer/응답 전송을 하지 않는다.
먼저 result/selection·고정 source descriptor를 읽어 release→밖에서 bounded fetch/검증→짧은 최종 Tx에서 현재 Guard·
동일 result/source/availability binding과 필요한 metadata를 재검증하는 후보로 분리한다.
그 사이 삭제/원격 부재는 current lifecycle과 구분하고 proof 실패 시 정상 응답을 만들지 않는다.
동일 불변 descriptor·현재 masked/raw availability를 결합할 구체 계약은 물리 설계 gate다. 새 grant 발급으로 Query를 mutation으로 바꾸지 않는다.

## selection·순서·팬아웃

Analysis는 Run/Revision/result hash·metric/role/reason/order에 bind한 selection을 먼저 결정한다.
기본 Unit 목록·metric 지정 집합·role/reason 조합은 Context DRAFT 규칙을 적용할 때만 사용하며 current optional query를 몰래 좁히지 않는다.
Unit total은 distinct unit, membership total은 membership, allocation total은 bundle, direct total은 direct record 단위다.
7종 role·복수 reason·related/prior/candidate overlap을 유지한다. Record는 Analysis metric/selection reference를 해석하지 않는다.
page의 bounded exact ID 집합을 Record에 넘기고 응답을 원 Analysis 순서로 조립한다. 누락/추가/다른 Revision·중복을 완전성 오류로 처리한다.

page/size/checked offset·max 100은 해당 계약을 따른다. 한 응답의 total은 같은 selection이고 page 간 동결 snapshot/cursor는 추가하지 않는다.
Run list의 createdAt DESC·opaque ID binary ASC tie-break 후보와 source section/selection의 UTF16_CODE_UNIT_ASC를 구분한다.
PostgreSQL C collation의 UTF-8 byte 순서가 모든 Unicode에서 UTF-16 code-unit 순서와 같다고 가정하지 않는다.
검증된 문자열의 derived UTF-16 sort key/index 등 물리 대안을 검토하고 원 ID/hash projection·정렬 규칙은 유지한다.
Snowflake/legacy UUID를 숫자로 변환하거나 Snowflake time을 createdAt 대신 사용하지 않는다.

allocation bundle은 원 allocationId·membership IDs·완전 record/snapshot chain을 유지하며 중간을 page로 자르지 않는다.
direct evidence는 가짜 allocation으로 만들지 않는다. page item 수 제한만으로 chain 내부 fan-out·메모리가 제한된다고 보지 않는다.
Record exact batch의 item/byte/complete-chain 계약·SQL plan/index·Core proxy/serializer 한도를 측정해야 한다.
지나치게 큰 bundle을 조용히 잘라내거나 근거 없는 새 GET 413/cap을 만들지 않는다. 해결이 필요하면 Context에서 wire를 먼저 검토한다.

## immutable projection·cache·수명

원 Metric 객체에 analysisRunId를 붙여 metricHash를 재생성하지 않는다. wrapper의 analysisResultHash·Run/summary와 분리한다.
Review per-Metric 통계를 유지하고 미정의 global count를 sum/union으로 만들지 않는다. full qualitySummary에는 같은 Revision의
qualityReport와 별도 capability를 결합한다. lineage/createdAt가 legacy에서 불명확하면 원 receipt/정책 검토가 필요하다.
금액/ID를 float64로 읽지 않고 JSON number·decimal string/sourceScale·null/false/0/[]를 필드별 정본대로 보존한다.

retained Go 결과는 Compute의 payload/ACK receipt TTL과 독립적이다. Raw-only 뒤 masked retained evidence는 읽을 수 있어도 raw URL을 복원하지 않는다.
cache가 있더라도 immutable content cache와 current authority/Guard를 분리하며 cache hit가 접근 허용 근거가 되지 않는다.
versioned read DRAFT의 no-store/Vary·summary reference는 독립 권한 token이 아니다. 실제 Core relay/cache 검증은 남아 있다.
HTTP request 취소는 그 read/stream만 종료하고 durable Run/Worker/삭제 작업을 취소하지 않는다.
