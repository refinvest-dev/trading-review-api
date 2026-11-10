# Ledger source 차이·미실행 수용 계획

상태: [Domain/모듈 계약 후보](README.md). 기존 Core/Compute source/테스트를 읽은 관측이며 새 Go 검증 완료가 아니다.
기존 IMP/IUC/IST/NWR/IPC·canonical TR-ACC 계획을 유지하고 아래는 Ledger 경계의 추가 수용 항목이다.

## source 리뷰

| ID | source 관측 | Go 검토·잔여 조건 |
|---|---|---|
| LGR-R01 | Core LedgerRevision은 Base AggregateRoot 상속이지만 실제 내용은 bounded descriptor·prepare/restore/publish | Go private immutable 값·New/Restore/일회 Stamp, 불필요한 Base/event buffer 없이 Session Run/대량 컬렉션과 분리 |
| LGR-R02 | Root Metadata는 JSON string nonblank, mapper는 object/array와 큰 collection 제거를 검사 | typed metadata/row 변환·완전 manifest/quality 복원 책임. stripped base를 full public payload로 반환하지 않음 |
| LGR-R03 | public createdAt/parent lineage 요구, Core Root/row/V5는 별도 createdAt·일반 parent DAG 표현이 없음 | 생성 시각 의미/영속 anchor·legacy/wire·DAG same-owner/Book/cycle를 상세화. publishedAt/ID 시각/[]로 누락 보정 금지 |
| LGR-R04 | Core Revision UUID·V5 PK/FK·::uuid 조회, public ID는 opaque string | 신규 Snowflake/legacy UUID typed 표현·혼합 저장/참조 인계·rollback. 기존 ID/공개 semantic ID 재작성 금지 |
| LGR-R05 | V5 record는 단일 evidence FK/JSON·Book scope PK, publication은 conflict 후 exact JSON 비교 | 논리 재사용/provenance·각 Revision membership·교차 Session 다른 내용·삭제 공유 closure 검증. 값만 같은 행 무조건 dedup 금지 |
| LGR-R06 | V5/V8 published rows는 BEFORE UPDATE 거절·여러 FK/PK 제약 | 새 membership INSERT/DELETE/lifecycle 권한·pointer·ACK/불변 집합은 별도 발행/삭제 계약. trigger만으로 전체 불변성 증명 금지 |
| LGR-R07 | membership semantic_order_key=item_identity·stage UTF-16 sort key·Book lock 아래 MAX+1 번호 | semantic hash/조회 정렬·같은 Book 번호 경합과 purge 뒤 증가/재사용 정책 검증, gapless 추정 금지 |
| LGR-R08 | Compute 내부 Episode/Manifest는 공개 projection보다 풍부하고 V8 supplement는 unit JSON row | 공개 vs private hash·V2 unit/allocation 1:1·0-unit V2와 V1/legacy 구분·실제 금액/근거 보존 |
| LGR-R09 | Core Store.find는 published Aggregate를 읽고 Import용 publication Reader는 최신 summary 선택 | Query View/command load 구분·exact provenance. canonical 두 Ledger/세 Analysis evidence surface의 구현/배포를 이 Reader로 증명하지 않음 |
| LGR-R10 | 공개 ReviewUnit은 analysisRunId, EvidenceItem은 membershipRole 포함·API Revision contentHash는 별도 필드 | Analysis context와 Record 근거 계약 분리·public req/res는 declared schema로 조립·content/input/result/bytes hash 매핑·ingress profile 후속 |

같은 source pin에서 [Core 순수 테스트](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/test/kotlin/com/refinvest/core/tradingreview/domain/LedgerRevisionTest.kt)는 publish 한 번·count/section·collection alias 일부를 검증한다.
실행한 Go 테스트가 아니며 전체 ownership/lineage/DB/증거 graph·새 ID/Query mapping을 대체하지 않는다.

## 새 미실행 계획

LGR-A01~A16은 **모두 미실행**이다. Domain 순수 fixture·DB 경합·API/consumer 검증의 적용 위치를 구분한다.

| ID | 조건/실행 | 기대 결과 |
|---|---|---|
| LGR-A01 | New/Restore의 zero/invalid ID·다른 Book/Session·prepared/published snapshot | 순수 구조 오류·잘못된 Restore 차단·새 ID/event/default 생성 없음 |
| LGR-A02 | 두 번 Stamp·ordinal 0/overflow·receiver 복사·private map/slice 변경 | 내용/ID 불변·정당한 stamp 한 번·alias/일반 setter 없음 |
| LGR-A03 | V1/V2 count keys·duplicate/missing section·nested count/zero | exact pair와 구조·독립 실제 수 검증, default/같은 count 다른 내용 통과 금지 |
| LGR-A04 | 공개 canonical IDs/refs·Unicode/Decimal·transport/private/public hash 변화 | frozen projection별 hash 구분·정본 oracle, ID 전부 제외/일반 JSON 대체 없음 |
| LGR-A05 | 신규 Snowflake/legacy UUID Revision·mixed FK/pointer/lineage·replay | 원 identity 보존·정당한 typed lookup·UUID cast/재발급/새 key 없음 |
| LGR-A06 | createdAt/lineage 누락·metadata/base JSON 이상·필수 public 필드 | 저장/정책 미해결을 완전 DTO로 위장하지 않음·현재값/[]/publishedAt 보정 없음 |
| LGR-A07 | 같은 Book/동일 내용 재사용·같은/다른 Session identity 충돌·동일 Position row 값 | 정본별 reuse/conflict/별도 Revision·source row identity, 다른 Revision 전체 누적 없음 |
| LGR-A08 | 다른 owner/Book·record/snapshot 혼입·공유 provenance 삭제 | 근거/소유 chain 검증·cross-owner 공유 없음·정당한 closure 밖 자료 보존 |
| LGR-A09 | manifest/quality base만 존재·missing/duplicate match/issue/근거·large collections | 완전 공개 내용/참조 검증·bounded 복원/순회, stripped base/잘라내기 성공 금지 |
| LGR-A10 | incomplete/ambiguous/excluded unit·allocation quantity/money/currency/reference 오류 | 제외 근거/count 유지·계산 추정/무조건 삭제/0 합성 없음 |
| LGR-A11 | V2 0-unit·supplement 누락/중복·V1/legacy 분석 요청 | zero-unit V2는 exact schema/proof로 판정·1:1 보존·미지원은 접수/dispatch 전 거절 |
| LGR-A12 | published membership 추가/수정·허가되지 않은 삭제·현재 Guard/Book 번호 경합·purge 뒤 발행 | 승인 publication/lifecycle·번호 정책·snapshot 불변·pointer/ACK 부분 공개 없음 |
| LGR-A13 | Record 공개 Facade를 Analysis/Workflow가 소비·same Tx 누락/closed scope | Domain/row/SDK 미노출·현재 Guard·R2/A2 단일 최종 공개·역의존 없음 |
| LGR-A14 | Revision Get/List의 빈/초과 page·parent 삭제·저장 손상·불완전 response | exact Revision·동일 items/total snapshot·현재 data Guard·latest/default 대체 없음 |
| LGR-A15 | Analysis run/unit/metric membership과 다른 Revision 근거·allocation page fan-out | Analysis 선택 문맥+Record chain 일치·chain 분할/누락 없이 page/count/hash·masked allowlist |
| LGR-A16 | raw-only 뒤 snapshot/새 분석·Session/Book purge·local stage/UNKNOWN 재개 | 보존 입력/정상 capability 유지·data 삭제 우선권·원 identity/proof·실제 부재/ACK 복구 |

publication/ACK·삭제/full lock graph·stage sealing의 기존 IPC/NWR/IST 계획과 함께 검증한다. 이 표가 같은 검증의 성공 상태를 승계하지 않는다.

## 남은 결정과 다음 작업

신규/legacy Revision ID 저장·createdAt anchor/lineage·complete manifest/quality/증거 page 조립·record 재사용/provenance와 삭제 closure는
정본/실제 source·물리 표현/consumer에 걸친 항목이다. Domain 설계를 위해 현재/default나 임의 wire/schema를 확정하지 않는다.
실제 target/history·authority/ingress·새 Guard/Store/SQL/Worker 업무 binding·운영 인계는 미검증이다.
[후속 Ledger Use Case 카드](../ledger-usecases/README.md)에 LUC-01~08·C/Q/Result·API 매핑·LP01~05 후보를 작성했다.
별도 source 리뷰 10건·새 계획 20건은 미실행이다. 다음은 LP 후보의 Context 계약/consumer·호환성·채택/전파 리뷰이며
이후 Analysis Domain과 Workflow로 이어간다. LP01의 시각 정의 등은 미채택이며 이 문서의 누락값 보정 금지를 자동 해제하지 않는다.

근거: [Root](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/LedgerRevision.kt)·[Mapper](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionPersistenceMapper.kt)·[Record](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionRecord.kt)·[Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V8](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·
[Compute 공개 무결성](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/normalization/result_integrity.py)·[Model](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/model.py)·[기존 API](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/openapi/core-api.yaml).
