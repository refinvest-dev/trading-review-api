# Ledger Use Case source 리뷰·미실행 수용 계획

상태: [Use Case/API 매핑 후보](README.md). LGR Domain 계획·IPC/NWR/IST·canonical TR-ACC를 유지하고 새 소비 경계의 계획을 연결한다.
이번에 실제 Query/Command·HTTP·SQL/경합/성능·운영 인계를 검증하지 않는다.

## source와 계약 차이

| ID | 관측 | Go 카드/후속 후보 |
|---|---|---|
| LUC-R01 | canonical Ledger get/list·Analysis unit/evidence 경로와 Core Store/summary Reader는 범위가 다름 | 두 public Query와 모듈 소비자 4개·발행 2개 분리. 검색 미발견을 전체 서비스 부재/미사용 증명으로 확대하지 않음 |
| LUC-R02 | list items는 단건과 같은 LedgerRevision·page size 1~100, 발행 정렬은 명시 부족 | 완전 DTO/빈 page total·같은 snapshot, ordinal 정렬 LP04·consumer 검토 |
| LUC-R03 | public createdAt 필수, Core row는 publishedAt만 보관 | LP01 첫 공개 시각 의미 우선 제안·legacy proof/충돌 이력, 미채택 상태의 임의 fallback 금지 |
| LUC-R04 | parentLedgerRevisionIds 필수·nullable lineage, source에 일반 DAG 저장 표현 없음 | LP03 known-none/unknown 구분·신규 재처리 lineage·cycle/범위·legacy mapping |
| LUC-R05 | Core UUID FK/cast·new Snowflake 결정·public opaque string | LP02 typed mixed ID/opaque text 이관 우선 후보, 저장/모든 consumer·hash/복구 검증 |
| LUC-R06 | full TradingQualityReport가 qualitySummary·source는 stripped base+큰 arrays | LP04 complete read/serialization·동시성/byte budget·새 schema는 명시 Context 전환 |
| LUC-R07 | evidence flat item·allocationId/요청 metric 선택자 없음, chain 원자성·role 문맥 차이 | LP05 bundle·selection 문맥·분모/page/ordering/hash·fan-out/legacy 수용 |
| LUC-R08 | operation별 400/403/5xx·410 선언 차이·현재 Ledger ingress profile 없음 | 승인한 safe error/trace·service와 user 위임·route/authority 후속, 기존 profile 자동 확대 금지 |
| LUC-R09 | 일반 Publish와 Workflow 복합 공개는 다른 caller·private R2/result TTL·ACK lifecycle 초안 | Tx owner/참여자·private read 경계·prepare≠PERSISTED·미채택 판단 창, 새 public Publish/멱등 header 없음 |
| LUC-R10 | Analysis input은 immutable 두 artifacts·V2 supplement·bytes pin이 필요 | LUC-06 Query는 eligibility/read만, artifact 준비·grant/Run/dispatch는 Analysis command와 별도 lifecycle |

고정 Core TR application/web와 Web src의 직접 operation/경로 검색에서 대응 구현/호출을 찾지 못했다.
실제 배포/동적 route/generated consumer·다른 저장소를 전부 조사한 것은 아니다. 기존 query source/Context 스키마/새 Go 카드의 상태를 분리한다.
source [Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[Mapper](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionPersistenceMapper.kt)·[summary Reader](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingLedgerPublicationReader.kt)·[record](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionRecord.kt)를 참조한다.

## 새 미실행 수용 계획

LUC-A01~20은 **미실행**이며 Go 업무 수용 테스트가 추가/성공했다는 뜻이 아니다.

| ID | 조건/실행 | 기대 결과 |
|---|---|---|
| LUC-A01 | Get의 foreign/absent/tombstone·staging·정확 Revision/Session provenance | safe 의미·현재 data Guard·다른 latest/staging으로 대체 없음 |
| LUC-A02 | Get의 LP01 시각/lineage/quality 근거 누락·broken stored JSON | 불완전 DTO·default 0/[]/현재시각 성공 금지, 저장/정책 오류와 입력 구분 |
| LUC-A03 | List empty/초과 page·동시 publish/delete·큰 page*size | 동일 parent/items/total snapshot·checked offset·[]/total·approved 정렬 |
| LUC-A04 | List/Get complete quality·large arrays·proxy/serializer budget | required 필드/근거 완전·bounded resource·미승인 truncate/summary 교체 없음 |
| LUC-A05 | 신규 decimal/legacy UUID ID·reader/FK/pointer·Core/Compute consumer | 원 identity/hash·canonical parsing·typed lookup, 재발급/UUID cast 오류 숨김 없음 |
| LUC-A06 | Analysis가 metric/role page 선정 후 Record unit batch 조회·다른 Revision/누락 ID | exact ID 대응·Analysis total/순서 보존·후처리 filter/skip·Record selection 해석 없음 |
| LUC-A07 | GetRevisionUnit의 같은 문자열 ID/다른 Revision·unknown outcome/time | Revision-bound 조회·unknown/null 보존·분석 run ID 저장/추정 금지 |
| LUC-A08 | Evidence의 allocation/record/snapshot 혼입·masked allowlist·raw-only | 동일 Revision chain·정책별 projection·retained snapshot/actual raw 상태 구분 |
| LUC-A09 | 한 allocation의 큰 fan-out·page 경계·legacy flat/schema 혼합 | 승인 bundle/flat 의미·chain 분할/임의 allocation key/total 보정 없음 |
| LUC-A10 | EvidenceHash/ordering/version·같은 unit의 여러 metric role/exclusion·요청 선택자 부재 | 승인 문맥/projection만 결합·임의 default role/다른 metric·새 hash 대체 없음 |
| LUC-A11 | ResolveAnalysisSource의 V2 zero-unit·supplement 누락/중복·legacy V1 | exact pin/proof·1:1 검사·미지원은 Run/artifact/dispatch 전 거절 |
| LUC-A12 | Resolve Query 뒤 삭제/authority 변경·artifact 준비/grant/발행 | read DTO를 권한으로 재사용하지 않고 현재 data Guard 재검증·raw-only 보존 |
| LUC-A13 | Record query callback/취소·Rows/stream alias·consumer 종료 | 조회에 외부 쓰기 없음·bounded 동기 수명·Close/join·부재를 empty success로 숨기지 않음 |
| LUC-A14 | PublishNormalization 각 DML/CAS 실패·같은 identity/다른 hash | 전체 rollback 또는 full-binding Existing, 부분 pointer/Session/ACK 공개 없음 |
| LUC-A15 | Publish commit 응답 유실·late Worker/lease·ACK 전송 실패 | 원 key/fence/영속 receipt 복구·새 ID/발행 반복 없음·ACK만 재전송 |
| LUC-A16 | PublishPrepared Record 성공 뒤 Analysis 실패/commit UNKNOWN | R2/A2·lineage/최신 pair 원자성·R1/A1 유지/정확 복구, 중첩/독립 commit 금지 |
| LUC-A17 | prepared ref/input/result/lineage/범위 위조·현재 삭제 proof | 현재 모듈 권위로 fail closed·참여자 receipt만으로 공개 성공 없음 |
| LUC-A18 | service auth/위임/route 미지원·원문 driver/SDK·미선언 HTTP 실패 | lookup/업무 전 승인 경계·safe mapping·새 code/profile/499 독자 채택 없음 |
| LUC-A19 | Query browser abort·serialization 실패·발행 후 응답 실패 | bounded 요청 종료·다른 durable Run/삭제 취소 없음·commit 결과 보존 |
| LUC-A20 | LP01~05 신규/legacy/consumer 비교·same pinned main 증거 | 미채택/실행 상태 구분·원 public/vector bytes 보존·실제 scope 수용 없이 인계 완료 주장 없음 |

LGR-A·IPC/NWR의 Domain/저장/ACK 계획을 중복 성공으로 세지 않는다. artifact/export·Analysis public unit/evidence의 전체 카드와
실제 issuer/profile·DB target/history·부하/장애·migration은 별도 후속 검증이다.

## 다음 작업

[Context 계약 연결](../ledger-contract-review.md)에 ADR-077 DRAFT·같은 LP01~05의 의미/대안·consumer/호환성·
채택/전파 gate·새 14개 미실행 계획을 구체화했다. LUC/LGR와 중복 성공으로 세지 않는다.
새 active OpenAPI·ingress profile·ID migration을 활성화하지 않는다. 다음은 Analysis Domain·selection/Evidence·Lifecycle 경계이며 이후 Use Case/Workflow로 이어간다.
