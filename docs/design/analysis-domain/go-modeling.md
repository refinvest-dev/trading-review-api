# Analysis 모델의 Go 표현·검증·오류

상태: [Domain 설계 후보](README.md). 다음은 명세/발췌 예제이며 실제 패키지/함수를 생성하거나 컴파일한 것이 아니다.
[Go 규칙](../../architecture/11-go-design.md)·[상세 형식](../../architecture/21-coding-conventions.md)·
[Reader/Store](../../architecture/23-reader-store-contracts.md)·[오류](../../architecture/24-error-contracts.md)를 적용한다.

## 생성·복원·전이

| 경계 | 입력/출력 | 필수 검증·부작용 |
|---|---|---|
| NewRun | Application이 준 typed ID·owner/source/config/version/policy pin·시각 | 순수 구조/상호 일관성, 최초 PENDING·결과/terminal failure 없음. DB/clock/registry 호출 없음 |
| RestoreRun | lossless typed persisted snapshot | 현존 status/필수 pin·완료/failure 형식·내부 version 검증, 새 ID/default/event 생성 없음 |
| BindPreparedInput | Worker가 준비/검증한 두 artifact descriptors·input identity/hash·원 preparation binding | 원 source/현재 준비 binding·두 입력 구조의 once-only 고정. current Guard/claim/expectedVersion CAS는 Application/Store가 함께 강제. partial/빈 hash·다른 incarnation 재bind 금지 |
| MarkRunning | 확인한 원 Compute acceptance/현재 attempt binding·시각 | 정확한 기존 identity·유효 전이. stale acceptance가 current attempt를 덮지 않음 |
| Complete | 독립 검증·최종 Tx 참여의 bounded result facts | 결과 binding/허용 상태·완료 시각·단일 성공. Root 메서드만으로 relation closure/SQL 원자성 증명 못함 |
| Fail | 승인 safe failure·현재 실행 binding·시각 | terminal/cause 분류 유지·기존 성공 덮기 없음. Metric unavailable은 입력이 아님 |
| Snapshot/저장 | 값/깊은 copy·typed lossless shape | validate 재확인·zero/invalid 상태 거절. public DTO/SQL row 직접 반환 금지 |

private validate는 New/Restore·저장/업무 전이 경계에서 호출한다. 구조 검증과 외부 권위 검증은 다르다.
[AUC-01 입력 준비](../analysis-usecases/admission.md)에 따라 PENDING의 preparation pending과 준비 실패 FAILED는 input binding absent가 가능하다.
RUNNING/공개 전에는 두 입력/hash가 완전해야 하고, checkpoint 없이 absent를 유효한 준비 상태로 복원하거나 빈 hash를 채우지 않는다.
owner/Guard·V2 proof·현재 attempt CAS·exact version availability·hash oracle 검증은 Application/consumer Port/Adapter에서 함께 수행한다.
`New`가 성공했다는 이유로 DB에서 authority 확인을 생략하지 않는다. expectedVersion=0/행 0건을 무조건 conflict로 단정하지 않는다.

아래는 완료 상태의 모양을 확인하는 부분 발췌다. 구체 타입/나머지 case·binding 검사는 전체 설계/구현에서 이어진다.
`IsValid`는 typed 값의 문법/zero 검증이며 영속 result 존재를 증명하지 않는다.

```go
// run package 내부 발췌. 외부 DTO/Store/전체 상태 검증은 생략했다.
func (r *Run) validateTerminalShape() error {
    switch r.status {
    case Completed:
        if r.completion == nil || r.failure != nil {
            return ErrInvalidState
        }
        c := r.completion
        if !c.resultID.IsValid() || !c.resultHash.IsValid() ||
            !c.evidenceHash.IsValid() || r.finishedAt.IsZero() {
            return ErrInvalidState
        }
    case Failed:
        if r.failure == nil || r.completion != nil || r.finishedAt.IsZero() {
            return ErrInvalidState
        }
    case Pending, Running:
        if r.completion != nil || r.failure != nil || !r.finishedAt.IsZero() {
            return ErrInvalidState
        }
    default:
        return ErrInvalidState
    }
    return nil
}
```

completion은 result ID/hash 묶음이고 finishedAt은 Root의 공통 terminal 시각으로 두어 중복 시각 필드가 어긋나지 않게 한다.
completion/failure는 private owned 값이며 setter로 임의 교체하지 않는다. Snapshot/Restore도 root의 nullable·status 관계를 검사한다.
비공개 stage checkpoint/취소 intent를 기존 public status enum에 억지로 넣지 않는다. 생성된 Run의 receiver 복사를 해도
DB uniqueness·expectedVersion/fence가 single-writer 불변식을 강제해야 한다. mutex/BaseAggregate 상속은 대체 수단이 아니다.

## 값·소유권·ID

작은 immutable VO는 값 receiver, mutable Run은 pointer receiver를 일관되게 사용한다. constructor는 concrete `*Run,error`,
작은 consumer interface/함수 주입은 사용 지점에서 정의한다. `*Interface`·reflection DI·공통 Generic Aggregate는 만들지 않는다.
Aggregate/VO의 unexported field와 값 getter를 사용하고 arbitrary SetStatus/SetResult/SetConfig를 공개하지 않는다.
입력 map/slice/bytes와 getter/Snapshot의 중첩 collection은 깊은 복사 또는 명시 immutable ownership을 보장한다.
hash/pins가 포함된 map alias를 받아 두었다가 caller 변경으로 의미가 바뀌지 않게 한다. Rows/stream은 Domain getter가 아니다.

RunID·RevisionID·ResultID·MetricID·MembershipID·AttemptToken·Hash를 의미별 정의 타입으로 구분한다.
alias/string 하나로 통합하지 않으며 ID leaf package는 실제 cycle이 생길 때만 검토한다.
Source typed ID는 Record contract 경계에 맞춰 변환한다. hash bytes/문자열·UTC metadata·정본 lexical timestamp의 의미도 분리한다.
금액/기간/유리수·safe integer는 float64를 거치지 않는다. `time.Time`의 현재 Local/monotonic 값이나 `time.Duration` overflow로
wire의 canonical microseconds/rational 표현을 대체하지 않는다. NULL/0/미정은 별도 typed option/variant로 보존한다.
일괄 UTC 반올림·Unicode normalize·`strings.TrimSpace`로 원 hash 입력을 바꾸지 않는다.

## 패키지/파일 분리 기준

후보 책임 단위는 `modules/analysis/internal/domain/run`과 `domain/result`다. config/pins는 소비자가 같은 동안 run 안에 둔다.
분석 config·VersionSet은 입력과 접수가 함께 써서 `analysis/internal/domain`에 있고, 입력 identity는 `analysis/input/internal/domain`에 있다([ADR-0008](../../adr/0008-feature-packages-within-a-module.md#analysis-확대)).
run.go, state.go, config.go, pins.go, snapshot.go는 별도 이유/읽기 단위가 생길 때 나눈다.
result는 descriptor.go, metric.go, membership.go, relation.go 등 immutable item/검증 책임으로 나눌 수 있다.
각 struct마다 package·Metric 세 종류마다 새 directory·빈 identity/finding/port를 미리 만들지 않는다.
하나의 디렉터리에 서로 다른 책임을 무작정 늘리거나 큰 domain.go에 전 계층을 합치지 않는다.
파일 수는 고정 threshold가 아니라 변경 이유·같이 읽는 범위·소비자·의존 방향과 import cycle로 판단한다.
대량 item materialization/row mapper/HTTP schema·canonical wire parser는 Domain package 밖 해당 Adapter 책임이다.
순수 hash/참조 불변식 중 Domain에서 쓰는 값 검증과 versioned wire projection 구현을 분리한다.

## 오류·event

Domain 오류는 안정된 내부 종류와 안전한 의미를 제공한다. New의 invalid input과 Restore의 저장 손상은
Application/Adapter가 호출 문맥으로 분류한다. 같은 validate 실패를 전부 public 400으로 응답하지 않는다.
SQL/SDK 원문은 outbound 경계에서 safe Port 오류로 변환하고 `%w` chain에는 안전한 원인만 둔다.
classification에는 stale/current conflict·dependency·cancellation·commit UNKNOWN·rollback/cleanup 실패를 보존한다.
Domain error.Error()를 public message로 그대로 내보내거나 내부 enum을 새 공개 code로 자동 노출하지 않는다.
현재 approved safe ErrorResponse와 trace만 사용하며 취소 terminal/status·public/internal membership mapping은 Context 결정이 필요하다.

Domain event buffer는 실제 소비자가 있을 때 private 합성으로 도입한다. 모든 Entity에 event parent/interface를 강제하지 않는다.
메모리 event drain/clear는 commit이나 ACK Outbox 전송 완료가 아니다. 이 설계의 durability는 명시 Tx/receipt/outbox가 소유한다.
