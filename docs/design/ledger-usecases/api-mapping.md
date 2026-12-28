# Ledger req/res 매핑·source 차이의 LP 후보

상태: **Go 매핑/정합화 후보·미채택**. 현재 Context public/Compute OpenAPI·Core/Go runtime을 변경하지 않는다.
새 Core→Go Ledger profile·HTTP draft는 별도 Context 계약이며 현재 Account/Book·Import profile를 재사용한다고 가정하지 않는다.
이 가운데 Revision 단건·목록은 Context ADR-103이 채택했고 Go에 [격리 구현](../../../engineering/LEDGER_REVISION_READ_VERIFICATION.md)했다(2026-12-28).

## 경계와 필드 매핑

| 경계 | 입력/출력 소유 |
|---|---|
| 브라우저→Core | 기존 public path/query·Cookie 인증/해당 CSRF 정책·opaque ID. Core가 내부 credential/delegation/허용 trace를 재구성 |
| Core→Go Ledger ingress | service AND signed user identity·caller/operation·exact resource route registry는 후속 계약. 임의 owner header/기존 read proof 자동 승격 금지 |
| Go inbound→Application | strict path/query·검증한 owner scope→Query/Command. ctx는 bounded 취소/trace·업무 의존성은 명시 주입 |
| Record→Analysis/Workflow | 모듈 contract DTO·현재 Guard/Tx-bound capability. Aggregate/SDK·HTTP req/res·장기 stream/JWT 미노출 |
| Application Result→public response | declared schema의 필수/nullable·완전성·기존 hash/ID·승인된 code/message. raw JSON/driver/Domain error 직접 직렬화 금지 |

| LedgerRevision 필드 | Result의 근거 | 보정 금지/검토 |
|---|---|---|
| id/tradingBookId/revisionNumber | exact published Revision/Book ordinal | legacy ID 재발급·ID 정렬을 발행 순서로 추정 금지 |
| inputSetHash/hashSpecificationVersion | 원 Normalization input identity hash/spec | resultHash·transport SHA로 대체 금지 |
| sourceArtifacts/Session IDs·zone/product/mode | role별 두 입력과 MVP 한 Session의 immutable pin | raw locator/DEK·현재 registry·다른 Session 근거 합성 금지 |
| contentHash/reconciliationManifestHash | canonical records section hash·검증된 공개 manifest hash | manifestBase/JSONB 출력·전체 Analytics artifact bytes hash와 혼용 금지 |
| canonicalRecordCount/episodeCount | Revision membership·모든 unit population(제외 포함) | 대상 page 크기·eligible 수·미계산 0으로 대체 금지 |
| instrumentDescriptors·version sets·dataPolicyVersion | 고정 terms/normalizer/reconstruction/policy | 현재 실행 policy로 repin하거나 누락을 default로 채우지 않음 |
| coverage/completeness·capability/qualitySummary | 실제 verified role/report/projection | min/max로 completeness·account identity 증명 금지, full quality 누락/임의 truncation 금지 |
| parentLedgerRevisionIds/lineage | 검증된 parent DAG·실제 reprocessing provenance | normal known-none와 unknown legacy를 구분, []·null을 임의 합성하지 않음 |
| createdAt/publishedAt | 승인한 시각 의미와 영속 publication/생성 근거 | source에 없는 시각을 ID/Run/current clock에서 추정하지 않음. LP01 후보 참조 |

public ReviewUnit은 Analysis가 analysisRunId를 결합한다. Evidence membershipRole/exclusionReason도 해당 Analysis/metric 문맥이다.
Record의 reconstruction exclusions와 Analysis population role은 다른 값이다. 내부 Result를 public DTO로 alias하지 않는다.
Record가 보유한 allocationId가 현재 PositionAllocationEvidence 필드에 없다는 점도 mapping 차이다.

## 오류·timeout·멱등성

현 get responses는 200/401/404/410, list는 200/401/404다. unit/evidence도 operation별 409/410 선언이 다르다.
권한/owned tombstone·invalid page/ID·의존 실패·응답 mapping/보관 데이터 이상에 필요한 400/403/5xx와 공통 message/trace는
Context 정합화 대상이다. 미선언 status를 Go에서 새 공개 정책으로 확정하거나 장애를 404/빈 배열로 숨기지 않는다.
Core는 upstream auth/profile 오류와 사용자 권한 오류를 분리하고 internal envelope/HTML/redirect를 그대로 반환하지 않는다.

Query에는 public 멱등 키/재시도 claim이 없다. 내부 발행은 logical success/Run/attempt와 full stored binding으로 수렴한다.
request timeout/browser abort는 조회·응답만 끝내며 접수된 Run/삭제를 취소하지 않는다. internal RPC/장기 Worker budget·lease는 다르다.
query/serialization 실패를 Domain 400으로 바꾸지 않으며 새 499·무조건 replay 최초 상태를 만들지 않는다.

## LP01 — createdAt의 의미

**권장 제품 후보**: public Revision resource의 createdAt은 첫 committed publication의 영속 시각이며 publishedAt과 같은 값이다.
여기서 시각은 최초 성공한 publication Tx가 고정/저장한 publishedAt이다. DB commit의 실제 벽시각을 측정한 값이라는 뜻이 아니며
실패/UNKNOWN 재시도로 이미 확정된 시각을 덮지 않는다.
미공개 후보가 준비된 시각은 별도 내부 preparedAt/audit로 다룬다. 대안은 preparation 시각을 새 필드/이력으로 영속화하는 것이다.
공개 resource 생성과 내부 준비를 분리하면 source에 없는 과거 준비 시각을 만들 필요가 없다는 이유로 첫 안을 우선 제안한다.
이 정의는 아직 Context 미채택이며 현재 문서의 “publishedAt을 임의 대입하지 않음”을 자동 해제하지 않는다.
legacy publication 시각/실제 응답 이력을 검증하고 충돌/누락 이력을 분류한 뒤에만 projection한다. Snapshot source time/ID timestamp·Run.createdAt은 대체 근거가 아니다.

## LP02 — 신규/legacy Revision ID

**기술 우선 후보**: Domain RevisionID는 신규 canonical decimal Snowflake와 기존 canonical UUID를 구분해 보존하고
Go 소유 Revision 참조/PK/FK/pointer의 물리 표현은 opaque text로 통일하는 이관안을 우선 비교한다.
대안은 legacy/new 병행 column과 명시 mapping이다. canonical 값/참조를 보존하면서 새 ID를 저장할 수 있어야 한다.
TEXT 전환은 이번에 선택/실행한 migration이 아니다. 실제 catalog/history·FK/unique/index·UUID cast reader·Core proxy/consumer·
backup/rollback·checkpoint/lineage·Analytics input identity 영향을 확인한다. 기존 ID를 재발급하거나 canonical record ID를 Snowflake로 바꾸지 않는다.
public string 타입이 허용한다는 사실만으로 전체 consumer 호환성이 증명되지는 않는다.

## LP03 — lineage와 known-none

**권장 후보**: 새 일반 normalization은 검증된 known-empty parents, 재처리는 원 parent/target/VersionSet/manifest/result lineage를
불변 저장하고 same-owner/Book·self/duplicate/cycle 검증 뒤 공개한다. 기존 immutable input/hash를 바꾸지 않는다.
legacy의 [] projection은 해당 source 이력이 일반 import/no reprocessing임을 입증할 때만 가능하다.
정본의 required parent 배열·nullable lineage와 unknown historical provenance의 표현/거절 정책을 Context에서 확인하고 빈 배열로 일괄 backfill하지 않는다.

## LP04 — 완전 응답·정렬·한도

**권장 후보**: 기존 full LedgerRevision/qualitySummary shape를 유지하고 bounded read/직렬화로 완전한 내용을 전달한다.
list는 Book revisionNumber DESC·명시 tie-break를 제안하며 approved 정책/consumer로 검증하기 전 확정하지 않는다.
source qualityBase만 반환하는 안·issue truncation·별도 작은 summary로 몰래 교체하는 안은 완전성 요구와 맞지 않는다.
page size 1~100과 item/quality byte budget은 다르다. Core proxy/Go parser·serialization·동시성/네트워크 한도를 실측한다.
정상 payload를 반복 거절할 한도를 임의 배포하지 않는다. 기존 shape로 수용이 어렵다면 별도 summary/detail/page schema/version을
Context에서 명시 설계하고 소비자와 전환하며, GET에 임의 413/code를 추가해 문제를 숨기지 않는다.

## LP05 — Evidence page와 allocation bundle

현재 EvidencePage는 allocation/record/sourceEvidence의 flat item을 반환하며 PositionAllocationEvidence에는 allocationId가 없다.
한 allocation에 여러 record/snapshot 근거가 있으면 row 단위 page와 allocation chain의 원자성이 충돌할 수 있다.
tradingRecordId+action 같은 임의 조합을 allocation identity로 쓰거나 page 경계에서 근거를 잘라내지 않는다.

**권장 제품 후보**는 명시적인 versioned bundle shape다: 한 page item이 allocationId와 allocation, 그 allocation의 record/snapshot
근거 집합을 가진다. 그 버전에서는 page/size/total이 bundle 수를 의미하고 Analysis membership role은 별도 검증된 문맥으로 결합한다.
대안은 flat array를 유지하면서 그룹 경계를 보존하는 의미를 명시하는 것이지만, size/total·중복 allocation/큰 fan-out의 호환성 증거가 필요하다.
bundle 한 개의 최대 fan-out·byte budget·ordering·evidenceHash projection과 version도 같이 확정해야 한다.
현재 evidence 요청에는 metricId/selection 식별자가 없으므로, 같은 unit이 metric마다 다른 membershipRole/exclusionReason을
가질 때의 문맥 선택도 미정이다. versioned 요청/명시 selection 문맥 또는 정본의 유일한 해석 규칙을 함께 검토하고
임의 SUPPORTING/default role·다른 metric의 exclusion을 합성하지 않는다.
이 문서는 새 endpoint/version 이름·필드 schema/hash를 정하거나 현재 flat API를 변경하지 않는다. legacy consumer와 병행/전환·정본 채택 뒤 구현한다.

LP01/03/04/05는 wire/제품·소비자 수용을, LP02는 기술 저장/consumer·운영 인계를 포함한다. 모두 현재 미채택 후보이며
문서 PR/정적 CI가 채택·runtime 활성화가 아니다. 후속 Context 계약 리뷰에서 같은 LP ID를 연결해 확정 범위/대안을 기록한다.

근거: [public schema](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/openapi/core-api.yaml)·[API §5/7](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_API.md)·
[Core record](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionRecord.kt)·[Mapper](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionPersistenceMapper.kt)·[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V8](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·
[Analytics identity](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md)·[Go ID 규약](../../architecture/21-coding-conventions.md#aggregate-id-snowflake).

## Context 후속 계약 리뷰 연결

[ADR-077 연결](../ledger-contract-review.md)에 같은 LP01~05의 제품 의미·대안·consumer/호환성·수용/전파 gate를 구체화했다.
후보는 여전히 미채택이다. 이 문서의 제안을 현재 OpenAPI/profile·DDL로 적용하지 않는다.
