# Public LedgerRevision 조회 카드

상태: [Use Case 후보](README.md). LP01~04·새 ingress/오류 추가는 [매핑 후보](api-mapping.md)의 미채택 상태를 따른다.

> 후속(2026-12-28): 두 조회는 Context ADR-103이 채택했고 Go에 [격리 구현](../../../engineering/LEDGER_REVISION_READ_VERIFICATION.md)했다(기본 꺼짐).
> 필드의 출처·오류·정렬은 그 정책을 따른다. 아래는 채택 전의 검토다.

## LUC-01 — GetLedgerRevision

| 항목 | 상세 |
|---|---|
| 목적/소유 | owner의 정확한 published Revision 조회. Record Query Application |
| Query | GetLedgerRevisionQuery: 검증 경로의 owner scope, RevisionID. 원 legacy UUID/신규 opaque ID 보존 |
| Result | RevisionDetailsResult: ID/Book/ordinal·원 input/role별 artifact pin·zone/product/mode·content/manifest hash·counts·terms/version·coverage/capability/quality·검증 lineage·public timestamps |
| Port | published Revision Reader·현재 data Guard/provenance projection. command Aggregate Load/Save 아님 |
| 현재 public 매핑 | GET `/ledger-revisions/{ledgerRevisionId}` → LedgerRevision, 200. full canonical records/full manifest를 inline하지 않음 |
| 미완성 결과 | required createdAt/parent/quality를 모르면 유효 DTO처럼 반환하지 않음. 현재값·다른 latest·[]/0으로 보정 금지 |

실행 순서는 actor/operation·ID 파싱 → 동일 read snapshot의 owner/Account/Book/data Guard → exact ID/provenance·완전 View →
public mapper다. ordinal/공개 시각·Session의 createdRevision과 source pin·필수 JSON/참조를 대조한다.
ID가 존재한다는 사실만으로 다른 Session/Book의 summary를 가져오지 않는다. staging은 published Reader의 조회 대상이 아니다.
이미 accepted된 불변 body를 조회하면서 raw TTL/세대 변화만으로 정상 data 접근을 막거나 정규화 작업을 다시 시작하지 않는다.

foreign/absent는 존재를 숨기는 의미, owned tombstone은 정본 410 정책, malformed/unsupported ID·저장 손상·권위 장애는 별도다.
현재 operation의 OpenAPI는 200/401/404/410을 선언한다. 새 400/403/5xx 선언·내부→public code/message는 Context에서 정합화해야 한다.
DB/권위 장애를 404·empty success로 축약하거나 파손 JSON을 사용자 입력 오류로 노출하지 않는다.

Result→req/res mapper는 `contentHash=ledgerContentHash`, `hashSpecificationVersion=input hash spec`을 지킨다.
내부 resultHash/result pair·stage/lease/ACK·Object locator/DEK는 public DTO에 독자 추가하지 않는다.
qualitySummary는 현 schema의 완전 TradingQualityReport이며 source qualityBase만 반환하거나 validationIssues를 잘라내지 않는다.
bounded 복원/직렬화와 core proxy 수신/응답 한도는 consumer 증거가 필요하다. LP 후보를 미채택 상태에서 동작으로 적용하지 않는다.

## LUC-02 — ListLedgerRevisions

| 항목 | 상세 |
|---|---|
| 목적/소유 | 한 Book의 공개 Revision 목록. Record Query Application |
| Query | ListLedgerRevisionsQuery: owner scope, BookID, page, size |
| Result | LedgerRevisionPageResult: items, page, size, total. 현 LedgerRevisionPage items는 단건과 같은 LedgerRevision shape |
| 값/순서 | page≥0·size 1~100·checked offset, 기본값은 현 parameter 계약. 우선 정렬은 Book revisionNumber DESC·ID tie-break 후보 |
| Port | 동일 parent/data Guard의 items/total을 구성하는 Reader. 무제한 FindAll/전체 membership 로드 없음 |
| 현재 public 매핑 | GET `/trading-books/{tradingBookId}/ledger-revisions` → LedgerRevisionPage, 200 |

parent 존재/owner/가시성과 total·items를 같은 snapshot에서 확인한다. empty Book/범위 밖 page에도 parent 판정·정확 total을 유지한다.
READ COMMITTED의 여러 SELECT 결과를 자동으로 같은 snapshot이라고 하지 않는다. one-statement projection 또는 명시 read snapshot을 선택·검증한다.
page 사이 동결은 보장하지 않는다. 새 Import가 이전 Revision 전체를 누적하지 않으므로 latest=전체 거래 이력·total record 수로 해석하지 않는다.
Book ordinal 순서의 정본/consumer 지원은 LP 매핑에서 검토한다. createdAt/DB insert 순서·opaque ID의 숫자/문자열 크기를 시간 순서로 추정하지 않는다.

현 schema는 작은 별도 list summary 타입이 아니다. items를 임의 축소 DTO로 바꾸거나 quality/required 필드를 생략하지 않는다.
대형 item/fan-out의 page byte budget·bounded serialization·consumer 한도는 확인하되 임의 새 cap/cursor·자료 truncation은 추가하지 않는다.
현재 responses는 200/401/404만 선언한다. invalid page/overflow·owned deleted parent·DB/권위 장애·응답 한도의 정확한 public mapping은 후속 Context 정합화다.

두 Query 모두 public 멱등 키·claim·worker 실행이 없고 request cancel은 다른 durable 작업의 취소가 아니다.
현재 API의 Cookie/CSRF/브라우저 인증 종료는 Core가 담당하며 Go 진입 service/delegation 계약은 별도로 필요하다.

근거: [기존 OpenAPI](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/openapi/core-api.yaml)·[API §5.2](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_API.md#52-ledgerrevision-response)·
[Core Store.find](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[summary Reader](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingLedgerPublicationReader.kt)·[row](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionRecord.kt)·[Mapper](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionPersistenceMapper.kt).
