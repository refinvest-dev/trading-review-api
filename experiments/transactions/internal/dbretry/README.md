# DB-only retry experiment

같은 transaction을 재사용하지 않고 전체 DB callback을 새 Tx로 재실행하는 시험 helper다.
실제 caller는 [retry_test.go](retry_test.go)와 [transport_test.go](../txscope/transport_test.go)다.
production 자동 재시도 library나 retry 횟수/backoff 정책으로 채택하지 않는다.

```go
err := dbretry.Run(ctx, maxAttempts, runner.Run, func(ctx context.Context, scope *txscope.Scope) error {
    // 새 scope로 module capability/Store를 binding하고 다시 조회·판단한다.
    // Compute/Storage/ACK 같은 외부 I/O와 이전 시도의 mutable model은 넣지 않는다.
    return executeDatabaseUnit(ctx, scope)
})
```

위 단편은 설명용이다. 원래 cause는 errors.Is/As로 유지하고 budget 소진은 별도 marker로 구분한다.
SQLSTATE 40001/40P01만 허용하며 UNKNOWN·cleanup 실패·취소·소진 budget은 중첩 SQLSTATE보다
우선한다. DB 오류 문자열을 비교하거나 개별 SQL만 재시도하지 않는다.

실제 충돌 검사는 같은 unique 임시 schema 안의 별도 두 connection·channel barrier를 사용한다.
실패 시도 event는 rollback되고 마지막 Tx ID만 남는지 확인한다. 모든 worker를 join한 뒤 DB를 정리한다.
실행 환경과 DB 안전 경계는 [상위 안내](../../README.md), 결과는
[장애 보고서](../../../../engineering/TRANSACTION_RECOVERY_SPIKE.md), 결정은
[ADR-0001](../../../../docs/adr/0001-transaction-bound-capabilities.md)을 따른다.
