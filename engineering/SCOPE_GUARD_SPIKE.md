# 모듈 조립·Scope Guard PostgreSQL 실험

검증일: 2026-11-07. [첫 Tx spike](TRANSACTION_SPIKE.md)의 후속이며 G01/G02의 일부 실행 증거다.
context ADR-072·제품 계약·ACK wire·기존 DB migration은 변경하지 않는다. ADR-073은 계속 초안이다.
production Tx 선택 ADR과 전체 Guard SQL 확정은 별도로 남긴다.

## 구현한 경계

[실험](../experiments/transactions/modulebound/README.md)은 실제 Go package로 다음을 검증한다.

1. 모듈 root의 New/Bind가 자기 nested internal의 Adapter/Application을 생성한다.
2. 공통 Runner의 같은 scope에 Record·Analysis Store를 binding한다. scope는 조립/adapter에만 있다.
3. Workflow는 공개 business contract와 작업별 Tx callback 함수를 소비한다. root handle·SQL·Tx가 없다.
4. Analysis는 Record Access/Control을 호출하고 자기 table만 변경한다. Record→Analysis 역방향 호출은 없다.
5. callback 종료 후 capability를 통한 DB 접근을 거절하고 Tx 누락 시 Pool로 대체하지 않는다.

실험용 `txscope.Scan`은 기존 수명/pool 검사 이후 한 row를 읽는 adapter 전용 helper다.
새 production database API로 채택하지 않는다. Scope/Tx의 병렬 사용도 허용하지 않는다.

## SQL baseline과 conflict matrix

실험은 PostgreSQL 17의 READ COMMITTED에서 **Account FOR UPDATE → Book FOR UPDATE** 순서로
잠근다. 대기 뒤 현재 owner·parent·blocked·Book generation을 다시 읽는다. 같은 Account의 모든
Book write를 직렬화하는 보수적인 baseline이다. shared parent lock이나 처리량 우위를 검증하지 않았다.

| 참여 경로 | fence | 자기 모듈 변경 |
|---|---|---|
| 표본 Revision/Analysis 발행 | Account → Book, ACTIVE + expected Book generation | Record Revision, Analysis Result |
| Book 삭제 접수 | Account → Book, owner/parent 재검증 | Record 차단/generation/request/targets, Analysis count/targets |
| Analysis purge | 같은 fence, 정확한 request/Book/current generation + 자기 plan | Analysis Result 삭제·checkpoint |
| Raw-only 표식 | 같은 fence, ACTIVE + expected Book generation | Raw generation만 변경 |

count와 INSERT SELECT target capture는 별도 문장이지만 공통 fence를 commit까지 유지한다.
표본의 모든 집합 변경 경로가 이 fence에 참여하므로 대상이 끼어들거나 purge로 사라지지 않는다.
Record는 자기 count를 저장하고 Analysis가 자기 count/target을 만든 뒤 공개 결과 count를 Record에
전달한다. Record가 Analysis table을 직접 세거나 수정하지 않는다. 전체 행을 Go slice에 적재하지 않는다.

## 실제 검증

환경: Go 1.27.3, pgx v5.12.0, Windows amd64 일반 실행, 로컬 PostgreSQL 17.
loopback `refinvest_integration`의 실행별 `tr_tx_<random>` schema만 사용하고 제거했다.

```text
gofmt -w 변경 Go 파일
go vet ./...
CGO_ENABLED=0 go test -count=1 -timeout=3m -json ./...
```

환경 변수는 실제 shell에 맞게 설정했다. `TRADING_REVIEW_REQUIRE_DB=1`로 실행했으며 DB 생략을
허용하지 않았다. **43 pass event(부모 4개 포함), 말단 검사 39개, test skip/fail 0개**다.
이전 실험 29개를 포함한다. DB를 사용하지 않는 architecture 검사도 합계에 포함한다.

| 시나리오 | 실제 관측/결과 |
|---|---|
| 삭제 먼저 → 발행 대기 | 실제 blocking PID 관계 확인, 삭제 commit 후 ErrBlocked, 늦은 결과 0개 |
| 삭제 먼저 → 기존 Revision의 Analysis 단독 발행 대기 | 실제 blocking 확인, Analysis가 Record Access를 재검증해 ErrBlocked, 늦은 Analysis 없음 |
| 발행 먼저 → 삭제 대기 | 실제 blocking PID 관계 확인, commit된 새 Revision/Analysis 모두 count/targets 포함 |
| 삭제 접수 중 Analysis DB constraint 오류 | SQLSTATE 23514, 차단/generation/request/양쪽 targets 전체 rollback, 이후 정상 발행 가능 |
| Record 성공 후 Analysis 발행 constraint 오류 | SQLSTATE 23514, 양쪽 새 결과 없음 |
| owner·Account/Book parent·generation 불일치 | Tx 안에서 각각 거절, 새 Revision 없음 |
| Raw-only 표식 이후 발행 | Book generation 유지, 기존 Revision/Analysis 보존, 유효 Book generation으로 신규 발행 가능 |
| 삭제 이후 Analysis purge | 정확한 control request일 때 진행, 없는/다른 request 거절, 반복 purge 안전 |
| purge가 fence 보유 → 정상 발행 대기 | 실제 blocking 확인, purge 후에도 정상 발행 거절, 원래 count/targets 보존 |
| 다른 owner의 Book/Analysis | count/target/purge 영향 없음 |
| 모듈 capability의 Tx 종료 후 호출·Tx 누락 | closed/no-Tx 오류, Pool fallback 없음 |
| 다른 모듈 nested internal import | 음성 fixture를 Go list가 실제 거절, 단순 syntax 오류와 구분 |
| Workflow/Application/Port/Contract import | fixture 범위에서 DB/Tx/Adapter/root handle 의존 없음 |

경합 순서는 PID·channel handshake로 제어하고 `pg_blocking_pids`의 실제 대기를 확인한다.
고정 sleep만으로 대기를 추측하지 않으며, goroutine의 종료를 기다린 뒤 pool을 닫는다.
해당 음성 fixture는 testdata에 있어 정상 `go test ./...`의 제품 package로 취급되지 않는다.

기존 [transaction-spike CI](../.github/workflows/transaction-spike.yml)가 새 하위 package도 포함한다.
Linux에서 PostgreSQL 17과 race를 실행하며 원격 성공 여부는 실제 PR Actions 증적으로 확인한다.
앞선 Windows race loader 실패는 별도로 남기고 로컬 일반 실행을 race 성공으로 표시하지 않는다.

## 판단

Tx-bound capability의 모듈 root 조립은 현재 의존 규칙과 함께 컴파일되며 실제 교차 rollback을 유지했다.
따라서 [조립 후보](../docs/architecture/14-transaction-bound-composition.md)를 production 설계의
우선 검토안으로 구체화했다. 각 업무 계약에 공통 Tx 타입을 추가할 필요는 없었다.
capability binding의 allocation/복잡도 비용이나 처리량은 측정하지 않았다.

G01은 모듈 구조 fixture 증거를 추가했지만 실제 production facade·장애 복구·선택 ADR을 남긴다.
G02도 다음 이유로 전체 완료로 표시하지 않는다.

- Session/Raw Artifact/Run의 실제 계층·모든 write/grant 경로와 안정된 ID 정렬을 포함하지 않았다.
- account 삭제 cascade, 일곱 count/provenance, remediation·restore ledger를 구현하지 않았다.
- Raw 표식 하나를 Book row에 둔 것은 표본 구성이다. 실제 Artifact 모델·sourceDeletionGeneration 검증이 아니다.
- queue claim 종료 후 scope 재진입, lease fencing, queue inversion, deadlock/serialization retry는 미검증이다.
- fixture Actor는 검증된 호출자 입력을 가정한다. 서비스 인증·사용자 위임 token 검증은 구현하지 않았다.
- 발행/삭제/정상 조회 전체 wire, 시작된 조회·Signed URL 철회·실제 Object/Compute purge는 미검증이다.
- fixture의 차단 플래그·부분 Analysis purge로 Book 삭제 COMPLETED를 선언하지 않는다.

실제 제품 schema에서는 동일 fence에 참여하지 않는 write가 하나라도 있으면 이 증거를 그대로
확장할 수 없다. 실제 catalog/index·lock mode·모든 참여 경로를 다시 대조해야 한다.

## 근거

- context [서비스 경계](../../../context/docs/trading-review/TRADING_REVIEW_SERVICE_BOUNDARY.md),
  [Persistence 7.4](../../../context/docs/trading-review/TRADING_REVIEW_PERSISTENCE.md),
  [Runtime deletion](../../../context/docs/trading-review/compute-protocol/TRADING_RUNTIME_DELETION.md).
- Core source: `tradingreview/adapter/persistence/.../JdbcTradingDeletionWorkStore.kt`의 control/queue,
  `JdbcTradingBookDeletionCascade.kt`의 Account lock/count를 비교했다. 같은 구현을 복사하지 않았다.
- [PostgreSQL 17 isolation](https://www.postgresql.org/docs/17/transaction-iso.html),
  [explicit locking](https://www.postgresql.org/docs/17/explicit-locking.html),
  [blocking PID 함수](https://www.postgresql.org/docs/17/functions-info.html).
