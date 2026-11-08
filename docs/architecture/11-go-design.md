# Go 언어 특성과 설계 적용

상태: 문서 재검토 기준. 언어 동작과 이 서비스의 설계 선택을 구분한다.
API/Worker는 하나의 go.mod를 공유한다. 두 업무 모듈은 Go package 경계이며 별도 go.mod나
배포 서비스가 아니다. module은 `github.com/refinvest-dev/trading-review-api`, Go 1.27.3으로
초기화했다. 실제 컴파일·DB 검증은 [격리된 Tx 실험](../../engineering/TRANSACTION_SPIKE.md)부터
시작했다. 현재 API/Worker 기술 기반과 ownerquery는 구현했으며 업무 HTTP/Worker job·전체 이관은 미완료다.
구체적인 생성/복원/검증·합성은 [21번](21-coding-conventions.md), 파일/package 분리는
[22번](22-package-organization.md), 계층별 예제는 [07번](07-recipes.md)을 따른다.

## 패키지와 계층

Go의 은닉 단위는 package다. 디렉터리 하위 구조가 상위 package의 멤버가 되지 않으며 import
cycle은 허용되지 않는다. domain/port/application은 아키텍처상의 분류이고 파일 배치가 의존을
자동 강제하지 않는다. root internal은 외부 소비를, 모듈 중첩 internal은 형제 모듈 접근을 제한한다.
모듈 contract는 같은 서버 안에서만 공개된다. 외부 저장소용 SDK라는 뜻이 아니다.

한 application/book package 안에서는 비공개 helper를 직접 호출한다. 모든 파일마다 service/
interface/impl package를 만들지 않는다. 서로 다른 계층의 책임은 유지하되 작은 업무 함수까지
전부 동적 dispatch로 연결하지 않는다. package 이름은 book/importing처럼 문맥을 주고,
book.BookID 대신 book.ID 같은 중복을 줄이는 이름을 검토한다. stdlib와 겹치는 http 등의
package는 필요한 import 위치에서 recordhttp 등 명시 alias를 사용한다.

## 인터페이스와 Port

Go는 메서드 집합으로 인터페이스를 암묵적으로 만족한다. 실제 사용 지점의 필요한 메서드만
인터페이스로 정의한다. 소비자가 요구하는 outward 능력은 port/outbound에 둘 수 있으나
구현 클래스와 1:1인 interface나 mock만을 위한 interface를 만들지 않는다.

Use Case 경계와 Command/Result는 유지한다. inbound interface는 소비자가 실제로 필요한
추상화일 때 만든다. 단일 작업이면 handler가 필요로 하는 함수 값을 주입하는 것도 허용한다.
이 경우 port/inbound에 Command/Result를 두고 application의 구체 service를 handler가 import하지
않도록 module.go가 service 메서드를 연결한다. inbound adapter가 작은 interface를 소유하는 경우도
허용하되 동일 의미의 interface를 port와 adapter에 중복 선언하지 않는다.

모듈 간 contract는 안정된 DTO·오류 의미를 제공한다. 이미 작은 인터페이스가 소비자 요구와
같다면 직접 사용한다. 소비자에게 더 작은 메서드 집합이 실제로 필요하면 동일 DTO를 사용하는
소비자 인터페이스로 좁힐 수 있다. Go 구조적 만족으로 직접 주입하며 변환 없는 adapter는 만들지 않는다.
서명/DTO/오류 의미가 달라질 때만 adapter를 둔다. provider와 consumer의 작은 interface가 존재하는
것 자체를 중복 설계 오류로 판단하지 않고 실제 소비 범위와 필요성을 확인한다.

일반 생성자는 *Service/*Store 등 concrete 타입을 반환한다. 모듈 밖으로 내부 구현을 숨겨야 하는
capability accessor는 공개 contract 인터페이스 반환을 허용한다. *Interface는 사용하지 않는다.
필요한 구현에 compile-time interface assertion을 둔다. interface 안의 typed nil은 nil interface와
다르므로 생성자는 유효한 concrete dependency만 조립하고 오류 시 명시적 nil,error를 반환한다.
reflection으로 임의 typed nil을 수용하는 DI 계층을 만들지 않는다.

## Aggregate, 값과 복사

- 신규 Aggregate ID는 Snowflake를 사용한다. 소유별 `type ID int64` 등 정의 타입과 alias를 구분한다.
  기존 UUID Aggregate의 표현/인계는 [21번 ID 규칙](21-coding-conventions.md#aggregate-id-snowflake)을
  따르며 신규 생성 정책을 이유로 일괄 int64 변환하지 않는다. alias는 ID 혼용을 막지 않는다.
- exported struct는 `Book{}` zero value 생성과 값 복사를 완전히 막을 수 없다. 생성자만으로
  유효 상태가 강제된다고 쓰지 않는다. zero value가 무효인 Aggregate는 공개 전이/저장/복원 경계에서
  거절한다. Aggregate는 포인터로 다루되 단일 Use Case/Tx 안에서만 수정한다.
- 작은 VO는 값 receiver를 고려하고, 변경 가능한 Aggregate는 pointer receiver를 일관되게 사용한다.
- getter에 내부 slice/map/byte buffer를 그대로 반환하지 않는다. struct 값 복사는 내부 참조를
  깊게 복사하지 않는다. 필요한 깊이의 copy와 입력 ownership을 명시한다.
- 생성/복원 검증은 같은 불변식을 공유하되 복원이 생성 이벤트를 재발행하지 않도록 구분한다.
- DB row/JSON DTO를 Aggregate에 직접 unmarshal하지 않는다. 명시적 변환/Restore를 사용한다.
- sync.Mutex·atomic·pool/Tx가 든 객체를 복사하지 않는다. persistence row에 임의 mutex를 넣어
  프로세스 간 Guard를 구현하지 않는다. DB 잠금/CAS가 여러 Worker의 권위다.

## Context와 트랜잭션

I/O 경계는 ctx를 첫 인자로 받는다. nil을 전달하지 않고 취소 함수를 소유 scope에서 호출한다.
request context를 service struct에 장기 저장하지 않는다. trace/검증된 요청 actor는 좁은 typed
accessor로 읽고 업무 옵션/서비스 의존성은 명시적 인자로 전달한다.

Context의 동시 호출 안전성은 Value 안의 Tx·Aggregate·buffer까지 보장하지 않는다. Tx callback
안의 병렬 DB 작업은 금지한다. Tx 의존 전달은 ADR-0001의 명시 scope/Tx-bound capability를 따른다. Context에서 업무용 Tx를
찾아 의존성을 해석하지 않는다. 현재 Runner가 중첩/종료 scope 감지용 private Context 값을 사용하는
것은 수명 검사이며 application의 의존 주입 경로가 아니다. Tx 필수 검사·종료/foreign pool 거절을 유지한다.

Worker의 context는 프로세스 lifecycle과 durable job에서 구성한다. HTTP context에서 cancellation만
제거해 영속 실행을 대신하지 않는다. rollback/정리는 취소된 요청과 독립된 짧은 cleanup 예산으로
시도하고 원래 오류/panic을 보존한다. 현재 Runner와 bootstrap binding은 ADR-0001/16·17번을 따른다.

시간·precision·NULL·JSON/decimal은 [25번](25-time-values-null.md)의 필드별 경계를 따른다.

## 오류와 동시성

상세 규칙은 [24번](24-error-contracts.md)을 따른다. 오류는 error 값으로 반환한다.
errors.Is/As로 분류 가능한 업무 오류만 contract로 노출한다.
원인 wrapping은 %w 등으로 하되 DB driver 오류를 HTTP·모듈 계약으로 그대로 노출하지 않는다.
분기 문자열 비교, 정상 conflict/validation에 panic 사용, 같은 오류를 모든 계층에서 중복 로깅하는
방식은 피한다. 공개 오류와 내부 원인의 보존 범위를 adapter에서 명시한다.

goroutine마다 시작 주체·중단 신호·join/wait 주체·동시성 상한을 정한다. Context 취소만 호출하고
종료를 기다리지 않으면 pool 종료와 경합할 수 있다. 한 goroutine의 recover는 다른 goroutine의
panic을 처리하지 못한다. HTTP panic recovery가 Worker를 보호한다고 가정하지 않는다.
Tx 실행기는 해당 호출 goroutine의 panic에서 cleanup 후 전파한다. Worker 경계의 panic 정책은
프로세스 종료/관측/lease 회수로 명시하고 임의로 성공 처리하지 않는다.

## Stream·직렬화·시간

HTTP response body, DB rows, spool file, object reader의 소유자와 Close 책임을 명시한다.
rows.Err/Close/flush 오류를 놓치지 않는다. 무제한 ReadAll/JSON map 전체 적재를 사용하지 않는다.
Content-Length뿐 아니라 실제 수신량을 N+1 제한으로 확인하고 HTTP 압축 사용 시 제한 대상
bytes/hash 정의를 정본과 맞춘다. pool 반환을 위해 초과 body를 무제한 drain하지 않는다.
backpressure와 동시 stream 수를 제한하고 취소·실패 뒤 spool cleanup을 재시작 가능하게 만든다.

일반 encoding/json 출력이나 map 순회를 정본 canonical bytes로 간주하지 않는다. float64 디코딩을
통해 큰 ID·금액·유효숫자를 손실시키지 않는다. nil/empty collection, omitted/null/zero의 차이를
wire별로 명시한다. DB NULL을 업무의 실제 0으로 바꾸지 않는다.
time.Time의 monotonic 정보는 직렬화 후 유지되는 영속 deadline 근거가 아니다. DB에 절대 시각과
정책 pin을 저장하고 비교 시 timezone/precision을 정본에 맞춘다. time.Now 호출은 adapter 쪽으로
모으고 검증·retry jitter는 필요한 경우 소비자 clock/random 능력으로 주입한다.

## 근거와 적용 범위

공식 문서는 언어/표준 라이브러리의 근거이고 DDD 폴더 구조를 강제하지 않는다.
이 문서의 모듈/계층 선택은 해당 지침과 제품 정합성 요구를 조합한 프로젝트 결정이다.

- [Go module layout](https://go.dev/doc/modules/layout)
- [Go code review: Interfaces](https://go.dev/wiki/CodeReviewComments#interfaces)
- [Go code review: Goroutine Lifetimes](https://go.dev/wiki/CodeReviewComments#goroutine-lifetimes)
- [Effective Go](https://go.dev/doc/effective_go)
- [context package](https://pkg.go.dev/context)
