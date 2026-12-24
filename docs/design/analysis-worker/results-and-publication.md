# AW07~08 — 결과 수신·검증·공개

상태: [Worker 명세](README.md)의 후보. 상세 저장 원자성은 [stage/발행](../analysis-storage/publication-and-lifecycle.md)을 따른다.
현재 V1 SINGLE_RESOURCE·원 계산/hash·ACK 시점을 유지하며 새 chunk/range API를 만들지 않는다.

후속(2026-12-25): 일반 분석의 수신·보존·발행은 [D14](result-publication-and-ack.md)가 정리했다. 재처리의 복합 공개는 여기 후보로 남는다.

## AW07 descriptor부터 검증한다

claim/commit→새 parent-first Tx의 current Run/job/claim·source/input/version/config/attempt 확인 후 외부 descriptor를 요청한다.
descriptor의 job/logical/Run/payload·attempt/generation·input hash/spec·Config hash·전체 VersionSet·result schema/hash pair·
media/encoding/size/transport SHA·counts/digests/evidence/result hash·createdAt/expiresAt을 원 receipt/policy와 대조한다.
최초 create의 Accepted나 status resultHash만으로 descriptor 검증을 생략하지 않는다.

| 분기 | 후속 |
|---|---|
| current completed descriptor | negotiated cap과 유효 expiry 아래 단일 payload 수신 |
| old attempt/증가한 삭제 generation | 정확 job/Run·stale proof 검증 뒤 원 disposition/outbox 결정. stale bytes 다운로드는 필수가 아님 |
| nonterminal/FAILED/CANCELLED | 완료 payload를 기대하거나 부분 결과를 만들지 않음 |
| expiry 전 404·409/불일치 | 상태·원 receipt·시간 근거로 재관측/incident. 임의 완료/부재 처리 금지 |
| 실제 unverified payload expiry | 승인 실패/cleanup·원 결과 보존. 미검증 결과를 재구성하거나 Compute TTL을 늘리지 않음 |

local FAILED·policy timeout·취소 intent만으로 Analytics stale ACK 사유가 되지는 않는다.
발행 차단은 유지하되 현재 generation/attempt의 늦은 payload를 어떤 disposition으로 끝낼지는 승인 계약에 따라야 한다.

## 단일 payload·Go transport

정본 media type은 `application/vnd.refinvest.trading-analytics+json`, UTF-8/BOM 없음·identity encoding이다.
Content-Length가 없어도 actual streamed bytes를 세고 descriptor.byteSize/원 transport SHA를 비교한다.
cap 초과의 다음 byte에서 중단하며 잘린 파일을 정상 JSON/section stage로 처리하지 않는다.
ReadAll→전체 []byte→대형 map을 기본 수신 경로로 쓰지 않고 private bounded spool과 독립 download counter/checkpoint를 둔다.
불완전한 download는 같은 미만료 payload/descriptor로 전체 재요청할 수 있지만 Range resume·다른 payload 대체는 허용하지 않는다.
request context timeout은 이 전송의 결과이며 Compute attempt 증가나 작업 취소가 아니다.

Go [Transport/Response 문서](https://pkg.go.dev/net/http#Transport)의 자동 압축 해제를 고려한다.
payload client는 DisableCompression/명시 identity와 응답 Uncompressed/encoding을 검사해 실제 계약 bytes를 검증한다.
허용하지 않은 redirect를 따라 credential을 전달하지 않고, 모든 수신 경로에서 Body/파일 Close 책임을 지킨다.
또 Idempotency-Key와 재생 가능한 body가 있으면 Transport가 일부 network 오류를 재전송할 수 있다.
이 경우에도 원 key/고정 bytes·호출 deadline을 유지하고 한 Client.Do를 한 wire 전송이나 한 Compute attempt로 세지 않는다.
재사용 Client/Transport의 설정은 조립 시 고정하며 실행 중 공유 상태를 변경하지 않는다. 실제 adapter 정책/검증은 후속이다.

## sealed stage와 검증 실패

수신 transport proof→bounded append→SealStage→같은 immutable incarnation 검증→MarkVerified를 재개 가능한 checkpoint로 구분한다.
직접 전달된 VALIDATED bool·descriptor 선언 counts·마지막 page 개수만으로 전체 완전성을 인정하지 않는다.
정확 6 section·세 typed Metric/원 metricHash·Finding=[]·section/result/evidence hash·membership/relation·원 Record source closure를 독립 검증한다.
큰 section의 중복 ID/전체 참조/order 검사는 bounded index/spool·실제 저장 계약으로 해결하며 section 일부만 검사하고 통과시키지 않는다.
근거 없는 금액/분류값·0·누락 array를 합성하지 않는다. Go가 Metric 계산 엔진을 재실행하는 검증도 아니다.

기본 [encoding/json](https://pkg.go.dev/encoding/json)은 v1 duplicate/case-insensitive 동작을 고려해야 한다.
DisallowUnknownFields만으로 exact key·duplicate·required/null·정확 EOF가 검증됐다고 하지 않는다.
선택한 parser/options를 실제 toolchain에서 확인하고 안전한 정수/decimal lexeme·원 Unicode/scale를 보존한다.
invalid UTF-8·고립 surrogate를 replacement character로 조용히 바꾸지 않고 계약 위반으로 거절한다.
표준 Marshal 결과를 그대로 JCS/hash oracle로 간주하지 않는다. 새 JSON 패키지 채택은 이번 문서 범위가 아니다.

transport/hash/schema/source closure 실패는 원 sealed receipt와 안전한 원인 분류로 격리/cleanup한다.
무한 다운로드·다른 hash로 재stage·부분 public 결과·PERSISTED ACK를 만들지 않는다.
검증/후보 자원 저장 commit UNKNOWN은 원 intent/incarnation/권위 receipt로 조정하고 orphan purge를 보류한다.

## AW08 일반 발행과 private R2/A2

일반 발행은 Analysis의 짧은 Tx 안에서 current Record Guard·현재 claim/Run/attempt/input/version/config·sealed verified receipt를 재확인한다.
결과/완전 section index·Run COMPLETED·Record가 소유한 선택 pointer·확정 disposition/ACK Outbox를 동일 실제 Tx에 commit한다.
오래된 claim·삭제·다른 stage incarnation·pin 불일치를 terminal 성공으로 덮지 않는다. exact Existing은 원 성공 receipt만 반환한다.
부분 DML 오류는 callback까지 전파하고 모두 rollback한다. commit UNKNOWN은 원 publication identity/receipt로 복구하며 새 result/key를 만들지 않는다.

private R2/A2의 AW07 검증 완료는 Workflow가 소비할 prepared receipt다. 정상 Reader/list/latest나 public COMPLETED로 먼저 노출하지 않는다.
최종 Workflow Tx가 R2+A2·lineage/current pair·Reprocessing 완료·각 모듈 ACK를 함께 공개한다.
A2 실패/취소·known-abort는 R1/A1 유지, UNKNOWN은 이전/새 pair 전체의 원 receipt를 복구하며 부분 공개는 없다.
prepare/custody는 PERSISTED가 아니다. terminal TTL 이전 최종 판단·receipt 수명 문제는 ADR-073 gate이며 새 ACK/무기한 staging으로 해결하지 않는다.
