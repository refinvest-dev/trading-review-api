# Module-bound capability / Scope Guard fixture

앞선 Tx 실험을 module root·중첩 internal·작은 contract 구조로 확장한다.
운영 TradingRecord/Analysis 구현이나 제품 migration이 아니다. 제품 Aggregate·HTTP·Compute를
가짜 구현으로 채우지 않으며 표본 SQL로 조립 경계와 Guard interleaving을 검증한다.

## 배치

```text
modulebound/
  internal/modules/{tradingrecord,analysis}/
    module.go                     # 자기 Store/Service binding, 조립 전용
    contract/lifecycle.go          # 업무 타입·작은 능력, DB/Tx 없음
    internal/
      application/lifecycle.go    # 권한/상태 검증과 자기 Store 호출
      port/store.go               # 모듈 내부 소비자 persistence 계약
      adapter/postgres/store.go   # 자기 table SQL, 전달받은 Tx 참여
  internal/workflow/
    application/lifecycle.go      # 공개 contract·작업별 Tx 함수만 사용
    port/transactions.go          # Publish/Delete/Purge/Raw별 callback
  harness_test.go                 # bootstrap 역할, 공통 pool/Runner로 조립
  guard_test.go                   # 실제 PostgreSQL 경합
  architecture_test.go            # 경계와 음성 fixture 검사
  testdata/forbidden/analysis/    # 다른 모듈 nested internal import: 실패해야 함
```

Record가 Guard·Generation·삭제 요청을 소유한다. Analysis는 Record의 공개 Access/Control만
소비하고 자기 table만 읽고 쓴다. Workflow에는 모듈 root handle·pgx·txscope를 전달하지 않는다.
모든 Use Case에 interface를 만들지 않고 소비하는 Tx callback 함수도 사용한다.

## 실행과 안전

[상위 실험 실행법](../README.md)대로 DB 환경을 설정하고 root에서 실행한다.

```text
go vet ./...
go test -count=1 -timeout=3m ./...
go test -race -count=1 -timeout=3m ./...
```

검증에는 `TRADING_REVIEW_REQUIRE_DB=1`이 필요하다. 로컬 일반 실행과 Linux race 결과를
구분한다. 기존 testdb가 허용한 loopback `refinvest_integration`의 실행별 임시 schema 안에만
`mb_*` table을 만든다. 기존 서비스 table/history는 변경하지 않는다.

고정 sleep으로 경합 순서를 추정하지 않는다. 두 connection의 PID를 확보하고
`pg_blocking_pids(waiter)`에서 실제 holder를 확인한 뒤 commit을 허용한다.
실패·취소 시에는 goroutine을 join하고 나서 pool/schema를 정리한다.

## 의도적인 제한

- Account/Book을 모두 FOR UPDATE로 잠그는 보수적 baseline이다. 같은 Account의 다른 Book도
  직렬화되며 성능 최적화나 최종 production lock mode의 증거가 아니다.
- 고정 checklist는 표본 Revision/Analysis 두 종류뿐이다. 정본의 일곱 count, Session/Artifact/
  Run/lease/queue/회원 삭제는 구현하지 않는다.
- fixture의 Book row에 Raw 표식 하나를 둔다. 실제 Raw Artifact schema 제안이 아니며 불변
  sourceDeletionGeneration·Normalization 무효화·물리 Object purge를 검증하지 않는다.
- `blocked`는 fixture의 접근 차단 표식이다. 정본의 tombstone/control plane 전체를 구현하지 않는다.
- Analysis purge만 실행한다. Book 전체 삭제 완료·COMPLETED·실제 외부 자원 부재를 선언하지 않는다.
- ACK/VersionSet/hash/최신 pointer/compound reprocessing protocol은 별도 검증 대상이다.

결과와 남은 gate는 [보고서](../../../engineering/SCOPE_GUARD_SPIKE.md), 조립 방향은
[설계 문서](../../../docs/architecture/14-transaction-bound-composition.md)에 기록한다.
