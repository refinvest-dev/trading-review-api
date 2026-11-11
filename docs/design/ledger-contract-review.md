# Ledger Context 계약 리뷰 연결

상태: **구현 전 설계·LP01~05 미채택**. [Context PR](https://github.com/refinvest-dev/context/pull/60)과 고정 commit `17a0d2c71c9a4c95395b6f9d378e2983570f590b`를 참조한다.
ADR-077 DRAFT는 현재 public/Compute OpenAPI·업무 코드·DDL을 변경하지 않는다.
초안 merge·정적/기존 기술 CI 성공을 제품 채택·새 Go Ledger 업무 구현·이관 완료로 해석하지 않는다.

## 정본과 Go의 책임

| 문서 | 소유/읽을 내용 |
|---|---|
| [Context 계약 리뷰](https://github.com/refinvest-dev/context/blob/17a0d2c71c9a4c95395b6f9d378e2983570f590b/docs/TRADING_REVIEW_LEDGER_CONTRACT_DRAFT.md) | LP01~04 의미·대안·legacy/응답·공통 접근/발행 제약 |
| [Context evidence 리뷰](https://github.com/refinvest-dev/context/blob/17a0d2c71c9a4c95395b6f9d378e2983570f590b/docs/TRADING_REVIEW_LEDGER_EVIDENCE_DRAFT.md) | LP05 bundle·selection·pagination·fan-out·version/hash·flat 호환 |
| [Context consumer·gate](https://github.com/refinvest-dev/context/blob/17a0d2c71c9a4c95395b6f9d378e2983570f590b/docs/TRADING_REVIEW_LEDGER_CONTRACT_ACCEPTANCE_DRAFT.md) | 고정 source·LR-G01~08·14개 미실행 계획·전파/복구 순서 |
| [Go LUC/API 매핑](ledger-usecases/api-mapping.md) | Query/Command→Result·req/res·모듈 DTO와 같은 LP ID의 제안 근거 |
| [Go Domain](ledger-domain/README.md) | immutable bounded Revision·membership/근거·V2 supplement·모듈 계약 |

Context는 제품 의미·API/version/hash·호환성 채택을 소유한다. Go는 Module First 계층/작은 소비자 Port,
typed ID·bounded Reader/Store·실제 Tx binding·물리 이관 설계를 소유한다. Context가 TEXT migration을 채택한 것은 아니다.

## 후보별 구현 전 조건

| 후보 | Context 우선안 | Go에서 남은 검토·구현 범위 |
|---|---|---|
| LP01 | 첫 성공 publication Tx에 저장한 stamp를 createdAt/publishedAt으로 해석 | 실제 legacy/응답 이력·precision/proof, UNKNOWN 원 stamp 복구. 지금 clock/ID/Run 시각 보정 금지 |
| LP02 | 신규 Snowflake·legacy UUID의 원 identity/string 유지 | TEXT vs dual-column·전체 FK/index/cast/pointer/ACK/checkpoint·Analytics inputHash·rollback·node 안전성 |
| LP03 | 입증된 ordinary는 known-none, 재처리 immutable DAG | unknown 처리 채택·reupload/closure·동일 owner/Book·cycle·최종 원자 저장. [] 추정 금지 |
| LP04 | full DTO/quality 유지·revisionNumber DESC 우선 제안 | 단일 응답 snapshot·동시 publish/delete·순서/decoder·bounded query/serializer/proxy 실측. cross-page 고정 snapshot 미보장 |
| LP05 | 명시 versioned allocation bundle·selection 문맥 우선 제안 | 실제 원 allocation identity·fan-out/chain·metric role/exclusion·hash oracle·legacy decoder/cache. 현재 flat API 교체 금지 |

LP01의 새 시각 의미는 아직 미채택이므로 Domain/Restore의 누락값 보정 금지를 해제하지 않는다.
Snowflake 결정은 이미 있지만 legacy Revision 재식별·semantic record/unit/snapshot ID 일괄 변환 권한은 아니다.
Normalization의 service ID hash 제외와 Analytics input identity의 ledgerRevisionId 포함을 구분한다.
한 응답의 total/items 일관성과 서로 다른 페이지 요청의 snapshot 고정도 다른 보장이다.

Evidence의 metricId만으로 selection이 유일한지·opaque reference가 필요한지, 한 bundle도 너무 큰 경우 complete-group
전달 방식을 재설계해야 하는지 Context/consumer와 결정한다. 새 token/path/version/오류를 Go에서 임의 만들지 않는다.
role을 SUPPORTING으로 기본화하거나 allocationId를 tradingRecordId+action으로 합성하지 않는다.

Analysis가 page/total/order를 정하고 Record는 bounded exact UnitIDs의 Revision-bound immutable 사실과 완전성을 제공한다.
Record는 metric selection을 해석하지 않고 누락을 skip해 total을 수정하지 않는다.
LUC-06은 eligibility/read이며 Run/Artifact/grant 준비는 별도 command다. V2 zero-unit과 legacy V1의 근거 부재를 구분한다.

일반 발행의 Record Tx owner와 R2/A2 최종 Workflow 참여자를 유지한다. Stage seal→고정 내용 독립 검증→MarkVerified와
현재 deletion proof·원 receipt 복구·모듈별 ACK Outbox commit 후 재전송은 기존 설계를 따른다.
private prepare는 PERSISTED가 아니며 일반 조회의 includeStaging 옵션으로 R2를 노출하지 않는다.
ADR-073 TTL/판단 창·ADR-074~076 위임 profile는 아직 별도 DRAFT다.

## 검증·전파의 현재 범위

- 현재 public 5개 operation/shape와 고정 Core/Compute/Web source를 대조했다. 직접 caller 검색 미발견은 전체 배포/외부 consumer 부재 증명이 아니다.
- Context 링크/source·기존 Normalization identity/result V1/V2·Analytics 정적 검사와 Markdown/impact planner 회귀 검사를 통과했다.
- 기존 LUC-A01~20/LGR-A01~16과 Context의 새 14개 계획은 미실행이다. HTTP/JWT/authority·업무 SQL/경합/성능·운영 DB 이관을 검증한 것은 아니다.
- Context의 새 Markdown은 integration docs/*.md→Core snapshot 대상이다. candidate preview/main 전파와 정책 채택을 구분한다.
  이번에는 새 YAML이 없으므로 integration mapping을 수정하지 않는다. Go는 고정 Context 링크를 쓰며 snapshot 체계 구축을 주장하지 않는다.
- 현재 Context OpenAPI/fixture·사용자 수정/환경 파일을 유지한다. 기존 Core/Compute smoke를 새 Go 업무 성공으로 승계하지 않는다.

실제 인계는 Core 기존 TR writer/Worker를 중단하고 같은 PostgreSQL의 TR 데이터만 Go에 넘기는 전제다.
신규 decimal ID가 생성된 뒤 UUID-only Core로 단순 복귀하는 rollback은 안전하다고 볼 수 없다.
전체 참조·새 접수/ACK·checkpoint와 복구 가능한 단일 writer 경로를 별도 검증한다.

## 다음 설계

[Analysis Domain 카드](analysis-domain/README.md)에 AnalysisRun·Config/source/input pin·불변 결과/Metric/Finding/Evidence·
selection identity·상태/불변식·Ledger 소비·Lifecycle와 Go 모델링을 기존 source에 대조해 구체화했다.
source 차이 12건을 기록했고 새 18개 수용 계획은 미실행이다. 다음은 Analysis Use Case·C/Q/Result·API DTO 카드이며 이후 저장/Workflow로 연결한다.
Ledger ingress wire·LP 채택·실제 이관 검증은 남은 gate이며 독립적인 설계 진행을 정책 승인으로 확대하지 않는다.
새 business code 작성은 명시 구현 전환과 확정 범위 이후다.
