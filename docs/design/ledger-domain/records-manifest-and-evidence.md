# Record·Membership·Manifest·Evidence·ReviewUnit

상태: [Ledger Domain 후보](README.md). Compute의 정규화/복원/계산을 Go에 재구현하지 않는다.
Go는 공개 결과의 독립 검증·불변 저장·현재 권한/삭제·조회/발행을 소유한다.

## Membership과 Provenance

```text
LedgerRevision -- LedgerRevisionRecord(recordId, semanticOrderKey) --> canonical TradingRecord
      |                                                               |
      +--> ReconciliationManifest --> ReviewUnit --> PositionAllocation +
      |                                                               |
      +--> V2 analyticsInputSupplement                                 v
                                                 SourceEvidenceSnapshot --> Artifact/row/hash
```

| 관계 | 불변식 |
|---|---|
| Revision→membership | `(revisionId,recordId)` unique·같은 owner/Book·고정 집합/순서. 새 Import는 자기 Session 입력만 포함 |
| record 행 | `(bookId,recordId,sourceEvidenceSnapshotId)` unique([ADR-101](https://github.com/refinvest-dev/context/blob/1d8b8d7ea38422a643e088dd65a8f45d78e5622e/docs/DECISIONS.md#adr-101--canonical-record-rows-per-source-evidence)). 내용이 같아도 다른 Session은 별도 행이고 membership이 evidence ID까지 고정 |
| 같은 Session identity/다른 내용 | RECORD_CONFLICT. 기존 accepted record를 update하거나 한 행을 골라 성공시키지 않음 |
| 다른 Session identity/다른 내용 | 별도 record/Revision으로 보존. 전체 Book 재import 병합/기존 record 덮기/새 Import 일괄 거절 금지 |
| Position History row | `(artifactId,sourceRowNumber)` identity. 값이 같은 두 row를 value dedup하지 않음 |
| record→snapshot | 정확 artifact/role·1-based source data row·source row/content hash·versioned masked snapshot 연결 |
| 공유 범위 | owner/Book 격리. raw hash가 같아도 cross-owner record/object/DEK·evidence 공유 금지 |

하나의 Trade row는 Execution/Fee/VenueReportedPnl 등 여러 record의 근거가 될 수 있다. snapshot을 각 record에 inline 복제하지 않는다.
Core record는 단일 sourceEvidenceSnapshotId FK와 JSON을 저장하고(V5, key는 V22) publication은 conflict 뒤 exact JSON도 비교한다.
논리적 여러 provenance relation을 이 schema만으로 완전히 지원한다고 하지 않는다. Session 사이 record 행 재사용은 없다.
public record/snapshot ID·hash/provenance가 달라지는 재사용을 값만 같은 record로 임의 합치지 않는다.

semanticOrderKey는 Revision membership의 정본 순서를 나타내며 원 CSV row·DB insertion order·임의 timestamp 정렬과 다르다.
Core는 item_identity를 저장한다. Go가 source 계약/검증 없이 같은 필드에 다른 정렬을 부여하거나 canonical hash를 다시 정의하지 않는다.
대량 membership은 bounded section/identity 순회와 참조 검사로 다루며 Root의 무제한 slice/ORM cascade로 로드하지 않는다.

## Manifest·ReviewUnit·Allocation

Manifest는 Revision에 정확히 하나의 논리적 불변 결과다. policy/version/input/terms·source coverage·unit/allocation·
reconciliation match/issue·quantity/fee/PnL conservation·capability/quality·provenance를 정본 version에 맞춰 결속한다.
Core의 manifestBase/qualityBase는 큰 collection을 뺀 bounded metadata다. 이것만을 full manifest로 노출/해시하지 않는다.
공개 manifest의 conservation 필드는 quantityConservationPassed/cashFlowConservationPassed다.
Compute private model의 별도 fee/PnL flag를 공개 schema/hash에 자동 추가하지 않는다.
물리 JSONB/child table/immutable object 분리는 소유권 분리가 아니며 완전한 공개 projection 복원과 같은 원자적 공개를 보장해야 한다.

ReviewUnit은 FUTURES_POSITION_EPISODE의 immutable 계산 결과이며 instrument/direction·필요한 nullable time/quantity/outcome·
reconstruction/reconciliation status·capability·exclusion/data quality·근거를 보존한다.
불완전/ambiguous/mismatch unit은 정본의 제외/quality 정책을 따르며 조용히 삭제하지 않는다. 제외 unit도 reviewUnitCount/episodeCount에 포함된다.
import ACCEPTED와 모든 unit이 분석 eligible인 상태는 다르다. metadata coverage min/max가 source completeness나 account identity를 증명하지 않는다.

Allocation은 해당 unit과 Revision membership의 canonical record에 결속하고 action·allocated quantity·fee/PnL·
reversal group/직접 근거를 보존한다. 참조가 존재한다는 FK만으로 금액/통화/방향·보존 법칙이 맞는 것은 아니다.
unknown/null과 검증된 zero·부재와 빈 배열을 구분하고 pinned terms/Decimal/sourceScale·정확 UTC 시각을 보존한다.
Go는 복원 matching/잔액 배분을 새로 추정하지 않으며 independent validation을 이유로 Compute 엔진 전체를 중복 구현하지 않는다.

## V2 Supplement와 Analytics 인계

Worker의 수신·검증·발행과 V2 선택 전환은 [결과 V2 발행 설계](../normalization-worker/result-v2-supplement.md)를 따른다.
V2의 unit별 직접 evidenceRecordIds·stableEpisodeTimeAvailable와 allocation별 evidence/실제 allocatedFee/PnL은
정규화 결과에서 독립 검증해 Revision과 함께 불변 저장한다. 논리 ReviewUnit/Allocation에 정확히 1:1로 대응해야 한다.
V8의 물리 unit row JSON과 논리 allocation row 대응은 같은 말이 아니다. 참조/누락/중복·금액/통화와 section/result hash를 검사한다.
**V2이고 ReviewUnit이 0개이면 supplement child row도 0개일 수 있다.** row 존재 여부만으로 V1/V2 지원 여부를 판단하지 않는다.
반대로 보충 입력이 없는 V1/legacy Revision을 record에서 추정하거나 0을 채워 Analytics 성공으로 만들지 않는다.
입력 호환성은 result pair·필수 supplement의 completeness/proof로 확인하고 없으면 ANALYTICS_INPUT_UNAVAILABLE로 접수 전 거절한다.

Analytics용 ledger artifact는 canonicalRecords·sourceEvidenceReferences·보충 engine input을, manifest artifact는 ReviewUnit 전체를
소유한다. 같은 ReviewUnit을 양쪽에 중복 삽입하지 않는다. published Revision에서만 bounded export하고 object bytes/transport SHA를
pin한다. ledgerContentHash는 이 export artifact 전체 hash가 아니며 manifestHash도 private Compute model hash가 아니다.
원본 raw가 삭제돼도 보존된 immutable 입력이 완전하면 data Guard와 capability 아래 분석할 수 있다.

## 조회·Privacy·삭제

Evidence bundle은 allocation→해당 Revision record→해당 snapshot의 chain을 검증한다. 다른 Revision/Book의 ID만 가져와 연결하지 않는다.
allowlisted source fields·masked identifier·role/row/hash·evidence/masking policy version만 노출한다.
raw UID/account fingerprint/full identifier·CSV full row·Object path/DEK·signed locator는 응답/log/trace에 넣지 않는다.
여기서 응답은 사용자 evidence DTO다. inter-service canonical projection과 사용자 masking projection은 다르며,
원 공개 결과 hash 입력을 UI용 값으로 재마스킹/치환하지 않는다. 정본에 없는 sensitive 필드를 결과에 추가하지도 않는다.
raw availability는 현재 raw 상태의 별도 projection이다. raw 삭제 뒤 retained snapshot은 유지하고 rawReparseAvailable=false를 표시한다.
snapshot/data scope 자체가 삭제되면 접근 불가이며 raw-only generation을 보존된 결과 전체의 접근 차단으로 쓰지 않는다.

Session/Book 삭제는 immutable dependency closure·공유 record/provenance 참조를 검증한다. 물리 FK/cascade나 reference count 하나만으로
다른 정상 Revision의 자료까지 지우거나 아직 참조되는 source snapshot을 고아로 만들지 않는다.
공유 관계가 삭제 scope에 미치는 정확한 closure/count와 lineage·cleanup은 Workflow 상세화에서 확인하고
metadata purge/TTL/Compute cancel을 실제 Object·key/runtime 부재로 선언하지 않는다.

근거: [V5 관계/불변 trigger](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V8 supplement](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·[Publication reuse](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·
[Staged references](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[Compute model](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/model.py)·[Reconciliation](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/reconciliation.py)·
[Analytics 입력 정본](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md)·[재구성 정본](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_RECONSTRUCTION.md).
