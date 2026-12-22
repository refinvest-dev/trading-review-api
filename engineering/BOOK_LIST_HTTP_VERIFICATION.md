# Book 목록 admission·HTTP capability 검증

기준일:2026-11-29. [ADR-088 정본](https://github.com/refinvest-dev/context/blob/02752398ec14de3b57daacf973c03dd392335d90/docs/TRADING_REVIEW_BOOK_LIST_POLICY.md)·[wire/consumer 계약](https://github.com/refinvest-dev/context/blob/02752398ec14de3b57daacf973c03dd392335d90/docs/TRADING_REVIEW_BOOK_LIST_WIRE_CONTRACT.md)을 Go 모듈 capability에 연결했다.
기준 Go main은`831ed1e11d2509db5492aed4a73bfcd894fea789`이다. 실제 Core issuer/Member/Main을 연결한 E2E나 운영 활성화 기록이 아니다.

## 조립과 권한

- [공개 모듈 API](../internal/modules/tradingrecord/owner_admission.go)의 Module.NewBookListAdmission/NewBookListHTTP를 제공한다.
  owneradmission.BookListQuery는 parent/page/size만 받으며 owner는 service credential·RS256·actor/profile·현재 authority를 통과한 Member에서 얻는다.
  기존 metadata Queries/AccountLister를 확대하지 않고 작은 BookLister를 별도로 제공한다.
- [private composition](../internal/modules/tradingrecord/internal/composition/book_list_admission.go)은 기존 ListBooks Query/Application/Tx-bound Reader와 빌린 pool/Runner를 연결한다.
  원격 authority는 resource Tx 밖에서 요청마다 한 번 호출한다. private request-local authorize closure는 검증 owner와 현재 context만 확인하며 전역 allow/Context 서비스 lookup을 만들지 않는다.
- [BookListProfile](../internal/modules/tradingrecord/internal/port/outbound/authority/profile.go)은 서버 메서드가 선택한다.
  기존 audience·JWT9개 claim·authority POST request/binding을 유지하고 exact Book scope·ListBooksAllowed를 분리한다.
  단건 ReadAllowed/Account 목록 허용은 Book 권한을 주지 않는다. zero/unknown profile fallback이나 allow cache는 없다.
- Gate/authority client를 닫는 close는 owner가 admission을 중단하고 요청을 drain/join한 뒤 호출한다. 빌린 pool을 닫지 않는다.
  기존 Main/config/metadata·Account 목록 runtime·Core route·DDL/migration·Domain/Application/SQL은 바꾸지 않았다.

## HTTP 입력과 응답

[Book parser](../internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery/book_list.go)는 한 번 decode한 canonical positive int64 parent ID와 엄격한 page/size를 검증한다.
정상 encoded digits를 허용하되 prefix/suffix alias·encoded delimiter·이중 decode·부호/leading0/overflow·중복/unknown query·body/encoding/trailer를 거절한다.
미지정0/20·page int32 호환 상한·size1~100·최대 int64 offset214748364700이다. pagination 문법만 [공통 HTTP input](../internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery/input.go)으로 옮겼으며 기존 Account parser 회귀를 유지한다.
Book 목록이 선택되지 않은 handler는 metadata callback으로 우회하지 않고404다. HEAD/command를 암묵 허용하지 않는다.

[Book encoder](../internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery/book_list_response.go)는 기존9필드 DTO를 사용한다.
내부 displayName·owner/generation·조회하지 않은 latest pointer를 노출하지 않는다. ID string·parent 일치·int64 total·page/size/count·중복/정렬·MVP enum·문자열·UTC 시각을 검사한다.
UTC로 변환한 뒤 year 범위도 확인한다. 보존 timezone 문자열에 새로운 생성 IANA 규칙을 재적용하지 않는다.
raw 값의 유한 budget→항목별 marshal/encoded16 KiB→누적2 MiB→최종 context 확인을 거쳐 성공 header를 쓴다. 최대100개의 compact 출력은 전체 cap보다 작지만 두 방어 제한을 유지한다.
임의 JSON을 받아들이는 parser를 새로 만들지 않았으며 typed9필드 출력이 depth3/100개2011 tokens 구조를 만든다. Core의 실제 bounded decoder/stream 적용은 후속이다. Handler의 논리 context deadline을 물리 socket write 종료/슬롯 수명 SLO로 해석하지 않으며 host Main의 timeout/drain과 별도로 수용해야 한다.

parent404 RESOURCE_NOT_FOUND·410 RESOURCE_DELETED는 정상 빈 목록과 구분한다. Account 목록의404/410→unavailable를 복사하지 않는다.
no-store·trace child·안전 오류·body/encoding을 포함한 request context·cancel/deadline은 기존 경계를 따른다. browser 취소를 장기 작업 취소/Run/receipt/ACK로 해석하지 않는다.

## 실제 검사와 한계

| 범위 | 실제 증거 | 후속 |
|---|---|---|
| BL-A01 관련 Go |실제 Go RS256 signer·세 scope 교차 거절·독립 caller deny·authority의 다른 scope reply6쌍·현재 Member 거절/no cache |실제 Kotlin Book issuer·Core primary state/kid/jti·Book scope operation 지원 |
| BL-A02 |canonical/encoded parent·page/size/default/max/unknown/중복·framing/선택·parent404/410·200[] |실제 public Core path/query 재구성과 status 일치 |
| BL-A03 |TLS→production Gate/Handler→authority peer→Application/실제 PG. parent×Book ACTIVE/ARCHIVED4종·foreign/absent/owned tombstone·삭제 child 제외 |실제 Deletion Use Case·전체 writer·raw/운영 수명 matrix |
| BL-A04 일부 |fixture SQL이 authority RPC 중 parent 상태/generation+tombstone을 commit한 뒤 새 read가410. 기존 Book Reader snapshot 회귀도 실행 |새 Book HTTP의 제어된 in-flight SQL snapshot·실제 삭제 graph |
| BL-A05 |bigint ID/UTC/9필드·실제 DB100개와16 KiB 초과 목록·범위 밖 total·합성 int64 max/oversize/escaped JSON·잘못된 결과 거절 |Core 선언/stream2 MiB·token/depth parser·Web lossless total·대량 count/offset 비용 |
| BL-A06 일부 |Book 권한 deny/close·authority 취소·handler deadline/cancel·DB 장애는 빈 성공 없음·빌린 pool 유지 |Book Main 선택/normal/forced drain·실제 browser abort/물리 slot/connection 수명 |

authority peer는 non-production TLS protocol fixture이고 Member table도 기존 test fixture stub이다. 실제 Core JWT verifier/Member DB가 아니다.
fixture SQL은 정상 삭제·archive 업무 API 구현을 대신하지 않는다. 기존 Account Main16개·snapshot8개나 새 test/subtest 수를 Book BL-A 전체 완료로 합산하지 않는다.
Account/Book/Guard row fingerprint는 순수 조회 전후 동일했다. 그 결과를 실제 전체 업무 DB/DDL·Run/outbox 수용 증거로 확대하지 않는다.

### 실행 결과

- Go1.27.3 API/Worker build와 전체 go vet 통과.
- 영향 HTTP/delegation/coreauthority/architecture package393개 test/subtest 통과, skip0.
- 첫 PostgreSQL 실행은78개 통과·1개 실패·skip0. 실제100개 page 시나리오가 기존 Account/Book fixture 초기화에서 중단돼 당시 미실행이었다.
  helper가 구체 오류를 숨기므로 원인을 Windows10014 또는 SQL 결함으로 확정하지 않는다. 첫 실패 로그를 보존했다.
- Book 대상 재실행7개(archive4종 subtest 포함)는 전부 통과·skip0. 실제100개 page·큰 offset·owned parent 오류·authority-time 삭제·취소/DB 장애·close/pool 경계를 확인했다. 자동 HTTP 재시도는 추가하지 않았다.
- 전체 `go test -json -p=2 -count=1 -timeout=4m ./...`는 **실패**했다.1922개 test/subtest 통과·8개 fail event·skip0이며 부모/subtest 실패를 별도 업무 사례로 합산하지 않는다.
  기존 bootstrap runtime listener, Account 생성 DB identity, Book 생성 fixture, Book metadata fixture/SQL blocker 관측에서 실패했다.
  SQL blocker 연결에서는 Windows connectex의 invalid pointer 메시지를 직접 관측했으며, 일반 listen/fixture/identity 실패의 세부 원인은 helper가 숨기므로 동일 원인으로 단정하지 않는다.
  새 Book admission/HTTP와 owneradmission package는 전체 실행에서도 통과했다. 위 실패를 무시하거나 전체 성공으로 표시하지 않는다.
  정확 head Linux CI의 전체/race·필수 PostgreSQL 결과를 별도로 확인한다.
- Windows 로컬은 CGO 비활성 toolchain이다. race 검증은 정확 PR head의 Linux CI에서 별도로 확인한다.

## 선행 계약 전파와 다음 구현

시작 시 integration #70 두 CI 실패는 모두 **Core 문서 snapshot 불일치**에서 중단됐다. 실제 E2E 성공이 아니다.
Core #162의 Context 전파 PR은 정확 head CI 성공·미병합 상태를 확인했다. Web public snapshot은 main에 반영돼 있었다.
새 Go component 검사는 기존 Go fixture의 분리된 loopback refinvest_integration/소유 임시 schema만 사용했으며 실제 Core→Go E2E를 실행하지 않았다.
후속 확인에서 Core #162가`206dd35659d59963c87c43ec569bfe628707b92e`로 병합됐고, 현재 Context 기준 Core 문서78개 snapshot 검사는 통과했다. 에이전트가 merge하지 않았다. 이는 전체 contract sync·실제 Book E2E·integration CI 재실행 성공과 별개다.

다음은 Core Book issuer/authority/proxy·strict decoder를 연결하고, 양쪽 Main의 Book 목록 독립 선택/공유 수명을 구현한 뒤 contract sync→실제 Book E2E 순서다.
실제 key/회원·DB history/FK/ID·단일 writer·backup restore·부하/운영 인계는 별도다.
