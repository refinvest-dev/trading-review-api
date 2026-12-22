# Tx-bound capability 조립

상태: [모듈·Guard 실험](../../engineering/SCOPE_GUARD_SPIKE.md)으로 구조와 일부 정합성을 확인한
구현 방향이다. [ADR-0001](../adr/0001-transaction-bound-capabilities.md)로 채택했다.
production Runner/API/Worker·전체 Guard SQL 완료를 뜻하지 않는다.
기존 [트랜잭션 비교](03-transactions.md), [조립 규칙](09-composition.md)을 구체화한다.

## 책임과 수명

| 위치 | 받는 값 | 책임 |
|---|---|---|
| bootstrap의 Tx bridge | 공통 Runner, 모듈 root handle | Tx 시작/종료, 같은 scope로 모듈 binding |
| root의 Bind → 자기 internal/composition | scope와 필요한 상대 business capability | 자기 Store/Application 생성·공개 capability 반환. 현재 ownerquery binding 이전 적용 |
| Workflow application | 작업별 Tx 함수·작은 공개 business contract | 교차 순서와 업무 오류 전파 |
| 모듈 Application | 자기 persistence port·허용된 상대 공개 contract | owner/Guard/state 검증 |
| 자기 PostgreSQL adapter | pool·유효 scope | 자기 table SQL, 기존 Tx 참여 |

[ADR-0004](../adr/0004-explicit-module-composition.md)는 상세 조립 위치를 자기 internal/composition으로 확정했다. 이후 [ADR-0008](../adr/0008-feature-packages-within-a-module.md)로
Account/Book 조회 binding은 `ownerread.Bind(pool, scope)`가 소유한다. 아래 Tx별 수명/소비자 함수 계약은 바꾸지 않는다.
기존 실험의 root 직접 연결은 당시 source이며 후속 [이전/회귀](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md)와 구분한다.

모듈 New는 장수 pool 같은 자원을 연결한다. Bind는 각 Tx callback 안에서 새 Store/Service를
만들고 callback이 끝나면 모두 만료된다. 업무 코드는 root Module/Bound 전체를 받지 않는다.
bootstrap의 bridge가 필요한 필드만 골라 넘긴다. capability에 Commit/Rollback/Begin을 넣지 않는다.

기술 scope가 module root/adapter의 조립 API에 나타나는 것은 허용된 기술 의존이다.
business contract→platform 예외를 만들거나 pgx.Tx를 application port에 노출하는 것과 구분한다.
ADR-0001은 의존 방향·수명/복구를 정한다. production의 실제 기술 타입·database API는
실제 소비자와 포팅할 때 이 기준에 맞춰 확정한다.

## 작은 소비자 함수

아래는 실제 실험의 Workflow port 형태다. rc/ac는 각 모듈의 공개 contract package다.
도메인 Aggregate·SQL row·Tx·공통 scope 타입은 없다.

```go
type PublishTx func(
    context.Context,
    func(context.Context, rc.Publication, ac.Publication) error,
) error

type DeleteTx func(
    context.Context,
    func(context.Context, rc.Deletion, ac.Deletion) error,
) error
```

Publish/Delete/Purge가 같은 거대한 UoW 인터페이스를 소비하지 않는다. 호출하는 작업에 필요한
참여자만 callback에 전달한다. 실제 소비자가 함수 하나면 함수 주입을 사용하며 별도의 동일한
interface/wrapper를 강제하지 않는다. Use Case 경계와 의존 역전은 유지한다.

## 조립 bridge 예시

아래 단편은 [실험 harness](../../experiments/transactions/modulebound/harness_test.go)의 조립을
간추린 것이다. 실행할 production bootstrap 파일이나 이미 존재하는 production import path가 아니다.

```go
publishTx := func(ctx context.Context,
    fn func(context.Context, rc.Publication, ac.Publication) error,
) error {
    return runner.Run(ctx, func(ctx context.Context, scope *txscope.Scope) error {
        records := recordModule.Bind(scope)
        analyses := analysisModule.Bind(scope, records.Access, records.Control)
        return fn(ctx, records.Publication, analyses.Publication)
    })
}
```

bridge는 Record → Analysis 순서로 binding하며 Analysis가 사용할 Record capability도 **같은
scope**에서 만든다. 미리 생성한 이전 Tx의 capability를 새 Tx에 재사용하지 않는다.
Record가 Analysis를 역호출하는 callback을 등록하지 않으며 런타임 순환을 만들지 않는다.
Workflow의 업무 순서는 bridge가 아니라 application에 남긴다.

## Guard는 현재 Tx에서 확인

Analysis가 이전 Revision DTO/Generation을 받았다는 사실만으로 발행을 허용하지 않는다.
공개 Record Access가 Account/Book fence를 확보하고 owner·parent·현재 차단·generation·Revision
소속을 확인한다. 삭제 제어 작업은 별도 Control로 정확한 request/Book/current generation과
모듈 소유 plan을 확인한다. ACTIVE 검사를 purge/ACK에 일괄 적용하지 않는다.

실험의 보수적 SQL 순서는 Account FOR UPDATE → Book FOR UPDATE다. 실제 모든 경로의
Session/Artifact/Run 잠금, count/provenance, queue 순서는 [Guard 설계](13-locking-publication.md)의
남은 gate다. 같은 fence 없이 COUNT와 target capture만 여러 번 실행하는 것으로는 충분하지 않다.

## Go에서 강제하는 부분과 남는 부분

- nested internal의 직접 import는 Go가 거절한다. 음성 fixture로 실제 오류를 확인했다.
- public contract/Workflow의 DB·Tx·Adapter import는 별도 검사가 필요하다. 현재 검사는 실험 범위다.
- 종료된 capability·Context 재사용과 Tx 누락은 runtime 오류다. Go type system만으로 수명을 막지 않는다.
- 구조적 인터페이스 만족으로 adapter가 port를 구현한다. port와 Store 사이 변환 없는 wrapper는 만들지 않는다.
- callback Context 전파·동일 goroutine의 순차 DB 접근·외부 I/O 배제는 호출 규약이다.
  새 Background로 별도 Runner를 시작하는 코드나 Tx의 병렬 사용을 자동 감지한다고 하지 않는다.
- callback의 driver 오류를 공개 API로 그대로 전파하는 것은 허용하지 않는다. 실험은 SQLSTATE를
  검증하기 위해 내부 원인을 보존하며 production 오류 mapping은 API 계약 단계에서 정의한다.

## production 포팅에 남은 일

실제 Use Case를 구현할 때 이 조립 형태를 적용하고 production import graph 검사·실제 schema의
Guard conflict matrix·환경별 장애 복구를 추가한다. ADR-0001의 수명·오류·조립 기준에 맞춰
정확한 production API와 검증 결과를 기록한다.
G01/G02의 일부 증거를 G03~G06이나 서비스 E2E 완료로 확대하지 않는다. ACK 정책 초안과도 독립적이다.

## 첫 실제 binding

[Account/Book 조회](17-account-book-owner-queries.md)에서 실제 ownerread.Bind→private reader/service와
bootstrap의 Runner bridge를 구현했다. Application/contract는 기술 scope나 module handle을 받지 않는다.
nil/종료/foreign scope는 조회를 거절하고 Pool fallback을 하지 않는다. 이 read capability는 단일 SQL
snapshot과 READ COMMITTED를 사용하며 발행/삭제 command의 잠금 capability를 대신하지 않는다.
