# Ledger Use Case·C/Q/Result·API 매핑 카드

상태: **구현 전 명세 후보**. 실제 Go Use Case/Port·HTTP·Store/SQL/DDL·새 profile를 추가하지 않는다.
기준: Go `ee43cdb7646b78877bbbb8ffee737d621c1d3c3f`, Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`, Core `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`.
[Ledger Domain/모듈 경계](../ledger-domain/README.md)와 [Import 통합 판정](../importing-decisions.md)에 이어 operation별로 구체화한다.
제품 정본은 Context [API](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_API.md)·[OpenAPI](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/openapi/core-api.yaml)·
[Persistence](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md)다. 아래 LP 후보는 미채택이다.

## 카드 범위와 읽기

| ID | 실제 소비 경계/명세 | 카드 |
|---|---|---|
| LUC-01 GetLedgerRevision | 현재 public get의 Record Query | [Revision 조회](revision-queries.md) |
| LUC-02 ListLedgerRevisions | 현재 public list의 Record Query | [Revision 조회](revision-queries.md) |
| LUC-03 ReadRevisionUnitBatch | Analysis가 pinned Revision의 unit 집합을 읽는 Record capability | [모듈 조회](module-queries.md) |
| LUC-04 GetRevisionUnit | Analysis가 선택 unit의 불변 값을 읽는 Record capability | [모듈 조회](module-queries.md) |
| LUC-05 ReadRevisionEvidence | Analysis가 allocation/record/masked snapshot bundle을 읽는 Record capability | [모듈 조회](module-queries.md) |
| LUC-06 ResolveAnalysisSource | Analysis 접수 전 source pin/capability/보충 입력 검증 | [모듈 조회](module-queries.md) |
| LUC-07 PublishNormalizationRevision | Worker가 Record의 일반 발행 command 호출 | [발행](publication.md) |
| LUC-08 PublishPreparedRevision | Workflow 최종 Tx 안에서 Record가 R2를 공개하는 참여 capability | [발행](publication.md) |

LUC-03~06은 모듈 소비자가 필요한 업무 능력이며 새 public endpoint 네 개가 아니다.
LUC-08은 독립 commit 권한 없는 참여자다. 모든 행을 별도 package/interface·BaseUseCase로 만드는 명세가 아니다.
[API 매핑·LP01~05](api-mapping.md)는 public req/res·모듈 DTO·source 차이의 후보를 구분한다.
[source 리뷰·수용 계획](review-and-acceptance.md)의 LUC-R01~R10·LUC-A01~20은 미실행이다.

## 입력·오류·수명 공통 규칙

inbound는 service/위임/operation·path/query/header/body를 검증해 server-owned owner scope를 만든다.
owner/id·서명되지 않은 header·임의 Expected struct는 권한 증명이 아니다. 현재 DB owner/parent·data Guard는 각 업무 경계가 다시 확인한다.
Record 모듈은 Analysis Domain/Repository를 import하지 않고 Analysis는 공개 contract만 소비한다.
현재 read-only authority/Import audience·scope를 Ledger에 자동 확대하지 않는다. 새 ingress profile는 Context 후속 계약이다.

```go
// 설명용 Application fragment. import/ID·scope·Result 정의 생략, 실제 compile 검증이 아니다.
type GetLedgerRevisionQuery struct {
    Scope OwnerScope
    RevisionID RevisionID
}
type GetLedgerRevision func(context.Context, GetLedgerRevisionQuery) (RevisionDetailsResult, error)
```

Command/Query는 업무 입력, Result는 업무 값/receipt다. public req/res·driver row·Aggregate·pgx.Tx와 alias하지 않는다.
동일 의미의 작은 consumer interface/함수를 주입하고 실제 변환이 있을 때만 adapter를 만든다.
ctx는 취소/trace 수명이며 Tx/service locator·JWT 저장소가 아니다. Domain 오류·Restore 손상·safe Port 오류를 구분한다.
raw driver/SDK를 %w/Join으로 공개 원인 chain에 붙이지 않고 typed 의미·UNKNOWN/cleanup 분류를 유지한다.

Query는 Reader projection이며 grant 발급/Artifact 생성·TTL purge·멱등 claim·Run 생성·Compute 제출을 하지 않는다.
읽기 결과가 admission/publication/grant의 미래 권한이 되지 않으며 쓰기 경계에서 현재 Guard를 재검증한다.
raw-only는 보존 Revision/입력/Analysis를 무효화하지 않는다. Scope 자체 삭제는 정상 조회/접수/발행을 차단한다.
일반 Query에 FOR UPDATE·public Idempotency-Key를 강제하지 않는다. snapshot 일관성과 현재 Guard·이미 시작된 응답 철회는 별개다.

public 조회 timeout/browser abort는 조회 수신만 끝내며 이미 commit된 작업/삭제/분석을 취소하지 않는다.
발행/참여 receipt는 commit 전 provisional이다. 외부 Compute/Storage/authority는 DB Tx 밖에서 호출하고
callback 오류/취소/panic·부분 DML 실패는 전체 rollback·유한 cleanup으로 처리한다.
