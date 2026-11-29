# Account 목록 실제 서비스 수용 지도

기준일:2026-11-29. [기존 Main 조립 검증](ACCOUNT_LIST_RUNTIME_VERIFICATION.md)의 component 범위 이후 수행한 integration 증거를 연결한다.
제품 정책은 Context ADR-087, harness/실행물은 integration 소유다. 동일 본문을 여기 복제하거나 기존 과거 실행을 다시 성공으로 쓰지 않는다.

| 별도 실행 | 고정 기록·실행 증적 | 확인한 범위 |
|---|---|---|
| 일반 Main16개 | [설명](https://github.com/refinvest-dev/integration/blob/a86ac04b28e64fa4b6c304642778b4c85a54ccc2/docs/account-list-service-e2e.md)·[JSON](https://github.com/refinvest-dev/integration/blob/a86ac04b28e64fa4b6c304642778b4c85a54ccc2/evidence/account-list-service/2026-11-29-main.json) | production Core bootJar→Go cmd/api→Core primary authority→Go Guard/PG. 독립 선택·실제 JWT/CSRF·입력·삭제 가시성·철회·bounded body·trace/취소/drain |
| snapshot8개 | [설명](https://github.com/refinvest-dev/integration/blob/48f072e05b2d44f65a98ae0aa229fd0ddf321400/docs/account-list-snapshot-e2e.md)·[JSON](https://github.com/refinvest-dev/integration/blob/48f072e05b2d44f65a98ae0aa229fd0ddf321400/evidence/account-list-service/2026-11-29-snapshot.json) | 일반 Main·fixture resource snapshot gate로 insert/삭제 commit 전후 items/total·정렬·현재 authority 거절/재허용 확인 |

숫자를 합산해 전체 AL-A 완료나24개 동일 시험으로 표시하지 않는다. 두 integration PR은 병합됐으며 merge 자체가 실행/운영 완료 근거는 아니다.
일반 Main 실행 harness는`df96ac239b81a9c9616aa0c544fe0ca7e0429ff8`, snapshot은`8262628ef447d85263b8be313d8672609f8bea10`이다.
위 링크 commit은 각 PR 최종 문서/증적 commit이다. 실행 source와 문서 commit을 혼동하지 않는다.
두 실행의 Context는`41d68dc735e3912932f56f098dd3dbad48034181`, Core는`674b82e66087719f57f45d76a264cfd7b3e9eb1c`, Go는`fc836c7ee9bbdb6e60f362a4597d03db5ed0f7e8`이다.

## 해석할 수 있는 범위

AL-A01~06/08~11의 관련 HTTP/authority/입력/본문·취소·수명 경로와 AL-A07의 제어된 snapshot 경합에 실제 증거가 생겼다.
각 assertion의 완결성은 원 기록으로 확인하며 이 문서가 전체 AL-A assertion이나 운영 gate를 닫지 않는다.
Long.MAX_VALUE/overflow decoder 입력은 실제 Go200 뒤 합성 응답이다. 해당 total의 실 DB row 수·대량 count 성능을 입증하지 않는다.
snapshot fixture는 view/함수/advisory gate와 직접 SQL writer를 사용했다. production SQL/격리 수준을 바꾸지 않았으며 실제 삭제 Use Case·전체 writer lock graph 검증은 아니다.
정상 상태+tombstone 시험을 정상 삭제 절차에서 status/generation 생략 허용으로 해석하지 않는다.

실패도 원 기록에 남긴다. 일반 실행의 ConnectionError, snapshot 재허용 단계의502 원인은 확정하지 않았다.
snapshot 검사 budget600초 만료는 서비스0개 상태의 실패이며 해당 모드 계약 검사만1200초로 늘린 뒤 재실행했다.
bounded relay 진단을 추가했지만 HTTP 자동 재시도나 원인 해결을 주장하지 않는다. 성공 run의 소유 프로세스/schema/TLS 자원 정리는 원 JSON을 따른다.

## 여전히 남은 경계

- Web은 snapshot sync 대상으로 포함했으며 실제 브라우저 목록 UI를 실행하지 않았다. Account consumer 부재 inventory와 native JS total precision probe는 [snapshot 기록](https://github.com/refinvest-dev/integration/blob/48f072e05b2d44f65a98ae0aa229fd0ddf321400/docs/account-list-snapshot-e2e.md)에 있다. 실제 consumer 구현 시 decoder/type·계산/표시/직렬화·브라우저 수용이 필요하다.
- Book 목록 HTTP/권한·생성/Import/Worker 구현·전체 삭제/재처리 수용을 Account 성공에서 추론하지 않는다.
- fleet/장애/대량 offset·count/heap/부하·운영 SLO, 실제 key/회원·DB history/FK/ID·backup restore·Core TR writer 중단/단일 writer 운영 인계는 별도다.

다음 개발 검토는 [Book 목록 HTTP 지도](../docs/design/book-list-http-review.md)다. 미채택 계약을 먼저 결정하고 wire/consumer 상세 후 구현한다.
