# Import 저장 계약·Tx 상세 검토안

상태: **구현 전 설계 후보**. 실제 Go Store/SQL/DDL·DB 적용·제품 정책 채택이 아니다.
기준: Go `5980d6b86d069c6887a0765158f64295693b47d4`, Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`, Core business/source `c5dc6dec95eadc02f6e407b0e70fcee2c583c336`.
[Domain](../importing-domain/README.md)·[9개 Use Case](../importing-usecases/README.md)·
[내부 HTTP 후보](../importing-http-contract-draft.md) 다음 단계다.
Context [Persistence](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md)·[Lifecycle](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_DATA_LIFECYCLE.md),
Go [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)·[Reader/Store](../../architecture/23-reader-store-contracts.md)가 우선한다.
ADR-076/074/075 초안 merge·schema/CI 성공은 정책 채택이나 쓰기 authority 준비 완료가 아니다.

## 읽기와 소유권

1. 이 문서: 실제 소비자의 작은 저장 능력과 모델/row·조회 전략.
2. [Tx·Guard](transactions-and-guards.md): 원자 단위·writer/lock graph·멱등/UNKNOWN·시각.
3. [Artifact·발행·ACK](artifacts-publication-and-ack.md): 외부 I/O/cleanup·staging·publication·purge/control.
4. [ID·값·인계](identity-and-handover.md): 실제 migration·NULL/시간/JSON·legacy·운영 gate.
5. [source 차이·수용 계획](review-and-acceptance.md): 10개 리뷰·24개 미실행 계획.
6. [계약 전파 현황](../../../engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md): source/CI/snapshot 시점과 설계·업무 이관의 구분.
7. [Raw-only 접수](../workflow-deletion-storage/raw-artifact-admission.md)·[실행 검증](../workflow-deletion-storage/raw-artifact-execution.md):
   ADR-098의 차단·고정 세대·작업 항목과 실제 부재, 중첩 의존성의 상세 설계.

TradingRecord가 Session/Artifact·NormalizationRun·Ledger/Guard·정규화 dispatch/ACK를 소유한다.
Run은 Session 소속 실행 모델이며 독립 상태/별도 table을 가져도 Session의 current Run·입력/삭제 권위를 우회하지 않는다.
Analysis는 공개 Revision/Guard·lifecycle capability로 협력하고 Workflow가 교차 Tx를 조율한다.
새 Workflow Aggregate/독립 엔진이나 모듈 간 내부 Repository 접근은 도입하지 않는다.

## 소비자별 저장 능력

아래는 **필요 능력 후보**다. 각 행을 별도 package/interface로 만들라는 지시가 아니며 같은 구현을 작은 consumer interface로 직접 주입할 수 있다.

| 소비자 | 필요한 Port/능력 후보 | 원자성·반환 의미 |
|---|---|---|
| GetImportSession | ImportReader.GetByID | owner/parent/현재 Guard·현재 Session/최대 두 Artifact·해당 publication View |
| ListImports | ImportReader.ListByBookID | 안정 정렬·bounded Items/Page/Size/Total·동일 snapshot 정책 |
| GetImportQualityReport | ImportQualityReader.GetBySessionID | 정확 Session publication의 report 또는 unavailable. mutable Aggregate 아님 |
| CreateImportSession | parent/생성 Guard·ImportSessionStore.Insert·멱등 claim/complete | RECEIVED·version 0·정책/버전 pin과 mapping 같은 Tx |
| UploadImportArtifact | command용 Session LoadByID·slot 변경 저장·멱등·후보 Object 채택/cleanup 기록 | 최대 두 artifact·verified descriptor·원 key mapping 원자 저장 |
| Validate/Retry | AdmissionWriter.Admit | Session 전이·새 Run/Attempt/Dispatch/audit·mapping 같은 Tx. 일반 Update로 우회 금지 |
| Worker 실행/결과 | 승인 입력/현재 Run·lease/attempt capability·bounded StageStore | 짧은 claim→commit→새 scope 검증 Tx. 외부 Compute는 Tx 밖 |
| 정상 발행 | PublicationStore.Publish | Revision·membership/근거·Session/Run/Book pointer·ACK Outbox 전체 원자 공개 |
| raw-only/Session 삭제 | Record lifecycle·삭제 request/count/checklist·필요 Analysis capability | target 범위 차단·세대·control과 모듈 차단의 동일 Tx |
| 삭제 polling/replay | DeletionReader/기존 request 조회 | 검증된 request owner control. Root purge 뒤 정상 조회와 다른 경로 |
| ACK/정리 Worker | ACK claim/CAS·resource cleanup·실제 부재 checkpoint | 업무 재발행 없이 재전송/재개. 단순 TTL/lease 만료는 부재 증명 아님 |

## Reader와 Store의 형태

Query는 Reader projection, 변경을 위한 Aggregate SELECT는 Store다. bool forUpdate로 하나의 method를
읽기/쓰기 권한·수명 전환 API로 쓰지 않는다. Tx-bound LoadByID의 owner/parent/잠금/현재성 조건을 계약에 명시한다.
GetByID는 단건 결과/오류, ListByBookID는 bounded page다. 이름이 필요하지 않은 Import에 LoadByName·범용 검색을 만들지 않는다.
다른 모듈에는 Domain Aggregate·persistence row·pgx.Tx를 반환하지 않는다.

```go
// 자기 모듈 internal port의 설명용 fragment. ID/View/모델·import는 생략했다.
type ImportReader interface {
    GetByID(context.Context, OwnerID, SessionID) (ImportView, error)
    ListByBookID(context.Context, ImportPageQuery) (ImportPage, error)
}

type SessionLoader interface {
    LoadByID(context.Context, OwnerID, SessionID) (*ImportSession, error)
}

type SessionInserter interface {
    Insert(context.Context, *ImportSession) error
}
```

실제 선언/compile 검증이 아니다. 한 consumer가 Get만 쓰면 함수/한 method만 주입한다.
같은 DTO/오류·서명이면 변환 없는 adapter·중복 inbound contract를 강제하지 않는다.
Application은 구체 PostgreSQL adapter를 모르고 module.go가 자기 내부를 조립한다.
bootstrap은 모듈 공개 binding만 사용하며 business contract에 기술 Scope를 노출하지 않는다.

## 생성·복원·저장 갱신

New는 명시 ID/시각·검증된 입력/부모 값·정책 pin으로 만든다. Load는 row→Snapshot→Restore로 복원하며
새 생성 이벤트·현재 정책 선택을 다시 실행하지 않는다. 원본 mutable slice/map/DEK byte alias를 노출하지 않는다.
Root는 두 Artifact와 필요한 current Run만 bounded 복원하고 ledger/result·Run history는 별도 projection/참조로 읽는다.

신규 Insert와 조건부 Update를 구분하고 JPA save/upsert·전체 graph cascade·SaveAll을 포팅하지 않는다.
Update는 명시 expected version/현재 Guard와 허용된 변화만 저장하며 0건을 무조건 optimistic conflict로 축약하지 않는다.
version n으로 로드해 전이한 모델의 저장은 n을 기대하고 성공 시 n+1을 반환하는 방향이다.
그 반환은 callback 안에서는 provisional이며 commit UNKNOWN에 영속 성공을 단정하지 않는다.
Aggregate를 adapter가 임의 mutation/재사용하지 않고 실패/새 Tx에는 새 Restore를 사용한다.

일반 Session Store의 허용 변경과 AdmissionWriter/PublicationStore/retention 전용 변경을 구분한다.
특히 Session.Update로 새 active Run이나 ACCEPTED/createdRevision을 일부만 기록하지 않는다.
writer가 사전 거절하면 아무 DML도 없고, 부분 DML 뒤 오류는 callback까지 전파해 전체 rollback한다.
오류를 bool false/정상 return으로 삼켜 앞선 변경을 commit하지 않는다.

## Query snapshot과 부재

Core Reader는 Aggregate를 복원하고 List마다 current Run·publication을 추가로 읽는다.
Go는 필요한 View만 단일 statement projection 또는 명시 일관된 read snapshot으로 구성하는 방향이다.
READ COMMITTED의 여러 statement에 걸친 parent/status/report/items/count가 자동으로 같은 snapshot이라고 하지 않는다.
목록 순서는 기존 `createdAt DESC, id DESC`, page 0/size 20·1~100, checked offset을 유지하고 새 cursor/임의 상한은 추가하지 않는다.

ACCEPTED는 정확히 Session의 createdRevision·검증된 report/coverage를 연결한다. 현재 Core publication Reader의
`ORDER BY published_at DESC LIMIT 1`을 유일성/동일 publication 증명으로 대신하지 않는다.
여러 Revision/version pair가 가능한 경로·pointer/provenance를 먼저 대조한다. 저장 이상은 빈 report/0/다른 latest로 보정하지 않는다.
raw-only 뒤 보존 결과 조회와 raw 재접근을 구분하고 staging은 일반 Reader에서 접근 불가다.
foreign/absent 404·owned tombstone 410과 장애/Restore 손상을 구분한다. 이미 시작된 조회의 응답 철회는 별도 정책이다.

근거: [Core Store](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/importsession/TradingImportSessionStore.kt), [Snapshot 복원](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingImportSessionSnapshots.kt), [Admission](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationAdmissionAdapter.kt),
[Publication Reader](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingLedgerPublicationReader.kt), [일반 Update write plan](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingImportSessionWritePlan.kt).

## 후속 Worker 실행 명세

[Normalization Worker 카드](../normalization-worker/README.md)에 10개 실행 단계의 claim/외부 작업/CAS·
생성 UNKNOWN·grant update·독립 counter/clock·bounded 수신/검증·publication/ACK·cleanup/drain을 연결했다.
source 리뷰 10건·새 28개 계획은 미실행이며 실제 Port/SQL/운영 수용은 남아 있다.
[전파 기록의 최신 절](../../../engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md#main-반영-후-재검증-완료)은
Core #128 merge 후 실제 main sync/smoke·clean SHA 증거를 기록한다. 이전 candidate 결과와 구분한다.

## 후속 Port·SQL 상세 계약

[Import 저장 Port/SQL](../importing-persistence/README.md)은 저장 경계의 원칙을 P01~P14의 메서드·receipt/오류·
Tx/CAS/counter·source 제약/index·전체 lock graph로 연결한다. 새 IPC-A01~16은 미실행이며
SQL/DDL 실행·운영 채택·Go 업무 구현은 아니다. 기술 우선안/물리 검증·인계의 후속 조건을 구분한다.
