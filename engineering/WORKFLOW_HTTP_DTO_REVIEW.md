# Workflow HTTP/DTO 후보 연결 검토 기록

상태: **문서 모델·경계 리뷰**, 2026-11-13. Context `dbde996080b3b3f607ce4b12637b464573cda895`의 [PR](https://github.com/refinvest-dev/context/pull/65)을 Go에 고정 연결했다.
시작 Go `ee125d71d8dc882907ea7798660569469b873cba`·Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa`·Core `3eb596eda23c94ec883ade2b34f694988d364b6a`·Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`·integration `171834cce4e42ed2fe6e3960d3849f8a37522c1c`·Web `9354dfe321ee8543c10e0914249f06d6643ca6db` 기준이다.
[Go 연결](../docs/design/workflow-http-dto-review.md)과 Context HTTP/DTO 후보를 함께 읽는다.

## 작성 범위와 판단

- 기존 삭제 4개·shared deletion status 1개의 Account/Book·Import 소유 registry/profile을 확인했다. 중복 Workflow route는 추가하지 않는다.
- 새 후보는 재처리 4개 public/internal method/path·namespace·reprocessing service/위임 profile과 operation scope다. runtime 등록이 아니다.
- requestedOutputs·type/config 조건·explicit retry parent·원 receipt/ErrorResponseV2의 recorded failure Run 연결 후보를 구체화했다.
- same-key replay의 원 admission 의미와 현재 권한/Run 상태·이번 trace를 구분했다. 고정 Compute ACK body와 HTTP 응답 bytes를 동일시하지 않는다.
- public/internal DTO↔C/Q/Result·phase-aware admission·private 공개/현재 authority·timeout/cancel/relay 경계를 연결했다.

이번은 문서 수준의 구체 후보다. 새 YAML/fixture/checker는 만들지 않았으며 완전 request나 schema 검증 예시인 것처럼 보이지 않게
JSON의 부분 projection/synthetic 오류를 구분했다. 현재 active Core/Compute OpenAPI·hash/vector·Go 업무 코드·DB/environment를 변경하지 않는다.
계산/상태/도메인 정본을 integration에 복제하거나 standalone Workflow Aggregate/engine·중복 DTO package를 생성하지 않는다.

## 선행 상태·근거

[Go #59](https://github.com/refinvest-dev/trading-review-api/pull/59)의 병합과 정확 PR head CI 성공을 확인했다.
시작 시 여섯 local HEAD와 조회한 remote main이 같았다. [Core snapshot #131](https://github.com/refinvest-dev/core-api/pull/131)은
시작 Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa` 전파용으로 조사 시 open이었다. 이번 candidate의 read-only impact plan은 현재 Core checkout에 문서 8개 변경(add 5, update 3)을 제시했다. snapshot apply/merge는 하지 않는다.
Context의 기존 문서 전파는 docs glob을 사용한다. 신규 OpenAPI를 추가하는 다음 단계는 integration exact 파일 분류/gate가 선행해야 한다.
이번 문서 검토를 최신 sync/smoke·Core relay/Go ingress·운영 이관 성공으로 해석하지 않는다.

## 실제 검사와 미실행

Go 변경 Markdown 10개·상대 링크 339개·anchor 7개·고정 source 경로 12개,
전체 Markdown 187개·상대 링크 1179개를 확인했다. Context 변경 7개 링크/source·JSON 문법 5개·삭제 registry 5개 대조,
기존 Markdown 회귀 3개/Analytics 정적 검사·candidate SHA의 read-only impact plan을 통과했다.
fence/공백·허용 변경 범위와 사용자/환경 파일 20개 hash 보존도 확인했다. 고정 source/JSON 문법 확인은 schema/업무 수용 검증이 아니다.
Context의 기존 Markdown 회귀/Analytics 정적 검사·candidate commit impact plan과 Go 문서/PR head CI 결과를 각각 기록한다.
문서 JSON 문법/중복 key 확인은 전체 request/response schema나 의미/해시 검증이 아니다. 부분 projection을 서버 입력 fixture로 쓰지 않는다.
로컬 기록은 ignored `workflow-http-dto-*.json`이며 integration의 제품 정본/장기 증적 체계로 커밋하지 않는다.

신규 OpenAPI/정적 schema validator·HTTP/JWT/service/위임·Member/commit 선형화·CSRF/trace/cache relay·consumer/legacy migration·
SQL/동시성/UNKNOWN·Compute child/Finding·private R2/A2/ACK 수명·Analytics actual absence·Worker/부하·DB/ID/backup restore·
단일 writer 인계·업무 E2E와 WR-DRAFT-01~14 semantic assertion은 미실행이다. ADR-079/073·다른 DRAFT는 미채택이다.

## 다음 작업

public/internal Workflow OpenAPI 초안과 정적 예제/위험 변이 검사로 후보를 표현한다.
그 전에 integration manifest·PowerShell draft gate의 exact 신규 파일/registry 분류를 준비하고 Core snapshot/Go 고정 연결 순서를 맞춘다.
실제 route/issuer/DTO·업무 구현 전환과 정책 채택은 명시한 범위의 별도 작업이다.
