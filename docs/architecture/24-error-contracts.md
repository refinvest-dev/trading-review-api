# 오류·예외·메시지·처리 규칙

상태: **확정된 Go 내부 작성 규약**. 이 문서는 기존 공개 API를 변경하지 않는다. 공개 code/status/message/
retryable과 details는 context 정본을 우선한다. 기술 분류의 예가 곧 신규 wire code는 아니다.
현재 구현/미구현 범위는 [구현 상태](../../engineering/IMPLEMENTATION_STATUS.md)를 확인한다.

## 반환과 소유권

예상 가능한 입력/권한/상태/충돌/의존성 실패는 error로 반환한다. panic은 업무 분기 수단이 아니다.
문자열 비교로 분기하지 않고 errors.Is로 의미, errors.As로 필요한 구조화된 정보를 확인한다.
추가 맥락이 없으면 계층마다 새로운 오류/wrapper를 만들지 않는다.

| 위치 | 소유하는 의미 | 제외할 정보 |
|---|---|---|
| domain | VO 불변식·허용 전이 | HTTP status·DB/SDK·사용자 응답 문구 |
| outbound port | 소비자가 처리할 부재·조건 충돌·외부 능력 실패 | 구체 driver/SDK 타입 |
| application/inbound contract | Use Case 입력·권한·상태·결과 의미 | 타 모듈 내부 Aggregate/Domain 오류 타입 |
| outbound adapter | 기술 실패를 port 의미로 변환 | 공개 경계로 전달하는 raw driver 오류 |
| inbound HTTP/Worker | 응답 또는 영속 실패·재시도/관측으로 변환 | Domain 오류의 무분별한 직접 직렬화 |
| bootstrap/runtime | 설정·시작·종료·정리 실패 | 실제 secret/접속 URL |

동일 의미의 기존 contract 오류를 직접 재사용할 수 있으면 중복 port 오류를 강제하지 않는다.
기본은 feature/domain package의 ErrX sentinel, 추가 정보가 필요할 때 XError다. 전역 BaseException/
DomainException 계층이나 모든 오류를 묶은 거대한 enum을 만들지 않는다. helper가 실제 필요한 경우에만
공통화하며 HTTP status/message를 Domain으로 끌어오지 않는다.

## 이름과 구조화된 오류 예

아래는 독립 컴파일 가능한 **설명용 package**다. 현재 Book.Scope 구현이나 production 오류 타입이 아니다.
추가 정보는 raw 입력값 대신 허용된 rule만 가진다. HTTP field/reason은 Adapter가 별도 allowlist로 변환한다.

```go
package book

import "errors"

var ErrInvalidName = errors.New("invalid book name")

type NameRule uint8

const (
	NameEmpty NameRule = iota + 1
	NameTooLong
	NameInvalidEncoding
)

type NameError struct{ Rule NameRule }

func (*NameError) Error() string { return "invalid book name" }
func (*NameError) Unwrap() error { return ErrInvalidName }
```

errors.Is로 ErrInvalidName을, errors.As로 *NameError.Rule을 확인한다. 알 수 없는 rule은 임의 상세문구로
출력하지 않는다. 오류 constructor도 typed nil error를 반환하지 않는다. 모든 오류에 field/code/cause/
stack을 필수로 넣거나 factory·interface를 일괄 생성하지 않는다.

## 오류 종류보다 발생 경로를 함께 본다

| 실패 경로 | 내부 의미 | 처리 기준 |
|---|---|---|
| 요청 DisplayName으로 NewName 실패 | 요청 값 위반 | 승인된 입력 오류로 변환 |
| DB row의 이름으로 Restore 실패 | 저장 상태/호환성 이상 | 사용자 400으로 바꾸지 않음 |
| 주입된 generator가 잘못된 ID 생성 | 기술/조립 이상 | 사용자 ID 입력 오류로 바꾸지 않음 |
| 권한 없는 owner의 row 부재 | 숨긴 리소스 | 정본대로 foreign/absent 동일 공개 |
| expected version 조건 실패 | 확인된 수정 경합 또는 조건 충돌 | [23번](23-reader-store-contracts.md)의 분류 |
| 의존성 장애 | capability unavailable | 부재/빈 데이터/성공으로 바꾸지 않음 |

같은 ErrInvalidName이라도 New의 사용자 입력과 Restore의 저장 값은 공개 의미가 다르다. 현재 ownerquery는
일부 내부 실패를 ErrUnavailable로 축약한다. 이 사실을 모든 command/모델의 최종 오류 분류로 일반화하지
않는다. 더 세밀한 진단은 내부에서 보완하고 새 공개 code/status가 필요하면 context에서 먼저 확정한다.

## 원인 보존과 경계

같은 내부 구현 범위에서는 `fmt.Errorf("load book: %w", err)`처럼 안전한 작업 맥락을 추가할 수 있다.
단, %w는 원인뿐 아니라 Error()의 원문도 연결한다. driver 오류를 %w/%v로 감싸기만 해서는 민감정보가
제거되지 않는다. SQL/인자/토큰/URL을 포함할 수 있는 원인은 Adapter/기술 조립 경계에서 다룬다.

모듈 공개 계약에는 합의한 오류와 DTO만 전달한다. Domain/driver 오류를 public sentinel과 errors.Join으로
묶어 원인 체인을 그대로 공개하지 않는다. 의미 변환 시에는 제한된 진단 경로에서 operation·허용된 category/
SQLSTATE·trace correlation을 남긴다. 원본 payload·statement·credential·owner 식별자를 자동 기록하지 않는다.

errors.Join 등으로 여러 원인이 있을 때 하나의 errors.Is 일치만 보고 조기 반환하지 않는다. UNKNOWN·
cleanup 실패·취소/deadline은 DB retry code보다 우선해 자동 재시도를 중단한다. 원래 업무 실패와 독립적인
cleanup 실패를 함께 보존·관측한다. commit 중 연결 취소를 곧 rollback 확정으로 해석하지 않는다.
세부 Tx 분류는 [ADR-0001](../adr/0001-transaction-bound-capabilities.md)을 유지한다.

## 메시지·상세 정보

| 표면 | 기준 |
|---|---|
| 내부 Error() | 짧은 영어 진단, raw 값/SQL/token을 넣지 않음 |
| API code | 정본의 안정된 식별자, 클라이언트 분기 근거 |
| API message | 안전한 계약 문구, err.Error() 직접 사용 금지 |
| API details | 승인된 field/reason 등만 명시 변환, 원본 값 자동 반영 금지 |
| UI 문구 | code/reason에 따라 표시, 내부 error 문자열 의존 금지 |

기존 ErrorResponse의 code/message/traceId/retryable/선택적 details를 유지한다. domain name→wire
displayName처럼 필드명을 명시적으로 연결한다. 신규 번역 체계를 도입하거나 기존 메시지를 일괄 교체하지 않는다.
정본에 없는 새로운 오류 표·공개 retryable 변경은 API 계약 검토 대상이다.

## 로깅·취소·panic·Worker

- Domain은 로그를 남기지 않는다. 같은 실패는 책임 있는 HTTP/Worker 실행 경계에서 대표 로그를 남긴다.
  Adapter에서 별도의 기술 진단이 필요하면 동일 사건을 ERROR로 중복 출력하지 않게 correlation/역할을 정한다.
- 정상적인 입력 거절/NotFound/conflict를 모두 ERROR로 기록하지 않는다. 빈발·이상 징후는 지표/정책으로 관측한다.
  독립적인 cleanup 실패는 별도 사건으로 기록할 수 있다.
- 브라우저 취소는 요청 Context 취소다. 연결이 끊긴 뒤 응답을 강제 전송하거나 durable Run을 취소하지 않는다.
  명시 작업 취소는 별도 승인된 command다. context.Canceled/DeadlineExceeded 의미는 유지한다.
- retryable=true/5xx만으로 자동 재시도하지 않는다. version conflict·서버 known-abort·UNKNOWN·작업 deadline과
  idempotency를 구분한다. corrupted stored state나 protocol 위반을 blind retry하지 않는다.
- Tx panic은 cleanup 뒤 원래 panic을 전파한다. HTTP 경계는 전송 가능 여부와 정리 상태를 확인해 안전한
  실패를 처리하며 이미 쓴 성공 header를 500으로 바꿀 수 있다고 가정하지 않는다. 정리/무결성이 불명확하면
  임의 계속 실행하지 않는다. fatal 종료와 자원 수명은 runtime 규약을 따른다.
- Worker는 goroutine별 책임 경계가 필요하다. 다른 goroutine의 recover가 보호해 준다고 가정하지 않는다.
  panic을 정상 terminal 결과로 저장하지 않으며 restart/lease·영속 checkpoint를 통한 복구를 구분한다.
- raw panic value/request/header dump를 기본 로그로 남기지 않는다. 진단 정보도 기존 보안·관측 정책을 따른다.

회원 권한 확인처럼 여러 기술 실패를 하나의 공개 오류로 합치는 곳은 고정 단계와 숫자만 Warn으로 남긴다.
현재 적용은 [16번의 회원 권한 확인 실패 진단](16-runtime-foundation.md#회원-권한-확인-실패-진단)이다.

기존 HTTPErrorLog는 발생만 기록하고, 현재 command의 세부 실패/진단 체계는 아직 구현하지 않았다.
규약 정의와 실제 recovery/mapping·지표 구축을 구분한다.

근거: [Go errors](https://go.dev/blog/go1.13-errors),
[errors package](https://pkg.go.dev/errors),
[panic/recover](https://go.dev/blog/defer-panic-and-recover).
