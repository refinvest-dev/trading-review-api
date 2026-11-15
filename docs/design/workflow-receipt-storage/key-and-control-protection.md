# key/control 저장·보호·회전

상태: **구현 전 기술 권고안**. [ADR-081](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md)이 허용한 최소 key/control 참조를 구체화한다.
알고리즘/KMS provider·암호화 구현/배포·온라인 key 회전을 채택/완료한 것은 아니다. 운영 key를 만들거나 환경 파일을 수정하지 않는다.

## 권고하는 세 표현

| 표현 | 목적/내용 | 접근/삭제 |
|---|---|---|
| lookup tag | 기존 owner+operation+exact key의 보호된 동일성 조회 표식·lookup epoch/codec 식별 | namespace 전용. public hash/Compute key와 분리. 정당한 예약 해제 때 제거 |
| protected key capsule | tag 회전/검증에 필요한 exact transport key만 암호화한 최소 key 참조 | 허용된 crypto adapter/정비 작업만 복호화. descriptor/Book 내용/원 응답 포함 금지 |
| scope/control header | 불변 예약 incarnation·삭제 scope/control ref·generation·policy/anchor revision/expiry와 내부 CAS 자료 | root purge 뒤에도 lookup. current Guard 대체 권한 아님 |

tag만 저장하면 lookup secret 회전 때 원 key를 재구성하지 못할 수 있다. 이번 권고는 제한된 encrypted capsule로 reindex 가능성을 남기는 방식이다.
capsule은 비식별 정보가 아니고 민감한 key 자료다. retired 상태에서도 허용된 최소 key 참조에만 한정하며 정상 원장/진단 payload 보존 예외로 쓰지 않는다.
실제 ciphertext 형식/보안 검토가 이 경계를 만족하지 못하면 해당 구현은 활성화하지 않는다. 평문 key·descriptor를 marker에 추가해 우회하지 않는다.

### namespace codec 후보

기존 public key는 [정본 parameter](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/openapi/core-api.yaml)의 ASCII `[A-Za-z0-9._~-]+`, 길이1~128 규칙이다.
trim·lowercase·URL decode·Unicode normalize를 적용하지 않는다. owner는 검증 Member identity, operation은 기존 requestTradingReprocessing이며 Book/profile/crypto epoch를 업무 namespace에 추가하지 않는다.

내부 framing 후보는 `domain-label + codec-version + length-prefixed(owner, operation, exact-key)`다.
owner 표현은 검증된 namespace codec의 안정된 identity 표현을 사용하고 legacy wire bytes/ID/hash는 별도로 보존한다. 구분자 단순 연결·JSON float 변환으로 충돌을 만들지 않는다.
tag 후보는 namespace 전용 secret을 쓰는 keyed digest다. 구체 primitive/크기·key custody·비교·collision 처리/벡터는 보안/물리 검증에서 확정한다.
이는 canonical logical SHA/AnalysisConfig hash·Compute fingerprint·ACK key가 아니다. tag/암호화 변경으로 업무 hash를 다시 계산하지 않는다.
물리 index에 crypto epoch가 있더라도 같은 업무 key의 구/신 표현을 독립 예약으로 취급할 수 없다.
tag hit는 capsule의 인증/binding과 exact key 동등성을 내부에서 검증한다. tag 충돌·치환·decrypt 불능을 정상 Replay/conflict/새 slot으로 숨기지 않고 안전한 기술/정합성 오류로 분류한다.
tag miss도 현재 권위 epoch/키 가용성이 확인돼야 의미가 있다. key provider 장애나 옛 index의 miss는 미접수/rollback 증거가 아니다.

## 암호화 envelope와 최소 수명

| 묶음 | 암호화/키 수명 요구 |
|---|---|
| live descriptor/필수 witness | 원장 수명과 명시 삭제. diagnostic 전용 key에 의존하지 않음 |
| 추가 진단 | 원 decision+P30D·삭제 우선. 원장과 독립 정리 가능한 자료/key 경계 |
| key capsule/최소 control | 유효 예약/삭제 차단 기간과 정당한 해제. 원장 key 삭제가 차단/회전을 손상시키지 않음 |

envelope에는 codec/key-version·nonce 등 검증 metadata를 두고 역할/namespace ref·slot incarnation·payload role/version을 authenticated binding에 포함하는 방향을 사용한다.
binding의 namespace ref는 tag/epoch 회전에도 안정적인 내부 참조다. payload version은 암호화한 내용의 버전이며 lease renew의 row version과 구분한다.
tag reindex/claim renew가 원 descriptor/decision/capsule의 업무 의미를 바꾸지 않는다. 암호화 role/내용이 바뀌면 해당 envelope의 인증 결속을 새 자료와 함께 검증한다.
다른 slot/역할의 ciphertext 치환을 정상 자료로 읽지 못해야 한다. 지원하지 않는 key/codec·인증 실패·필수 자료 누락은 명시 기술/정합성 오류다.
payload role별 최소 접근·키 분리와 bounded plaintext 취급을 지킨다. key material·원문/capsule·nonce/tag·descriptor를 로그/metric label/error details에 출력하지 않는다.
tag도 상관 가능한 민감 참조다. 운영 관측에는 안전한 제한된 작업 ref만 사용한다.
단순 decrypt key 삭제를 모든 DB/object/backup 실제 부재의 충분조건으로 선언하지 않는다. 기존 component proof·backup/quarantine 계약을 따른다.

KMS/network key 획득·회전·object I/O는 DB Tx 밖이다. adapter는 준비된 immutable key-profile로 유한한 로컬 암호 처리를 하고 Tx 안에서 해당 profile/원 자료 version의 유효성을 확인한다.
필요한 key version이 준비되지 않았으면 Tx를 끝내고 bounded profile/key를 준비한 뒤 새 Tx에서 원 자료/현재 profile을 재검증한다. DB 잠금을 잡고 KMS를 기다리거나 무조건 최신 key로 복호화하지 않는다.
service credential·위임 서명 key·Compute key와 용도/권한을 공유하지 않는다. Domain/Application에 KMS SDK·암호 키/pool handle을 노출하지 않는다.

## 초기 lookup secret 회전: 쓰기 차단 후 전환

초기 기술 권고는 복잡한 구/신 epoch의 온라인 admission을 도입하지 않고 **검증된 정비 경계에서 전환**하는 것이다.
envelope wrapping key 교체와 namespace lookup secret 교체는 다르다. 전자는 tag 동일성을 바꾸지 않으며 provider의 안전한 rewrap 지원은 별도 검증한다.

1. 기존 epoch를 권위로 둔 채 새 crypto profile/키 접근·rollback 가능성·삭제/control coverage를 준비한다. 원문/key를 파일로 추출하지 않는다.
2. admission·retire/release·cleanup·이관/복원 등 receipt를 변경하는 모든 writer를 차단하고 in-flight/UNKNOWN을 원 fence로 정리한다. HTTP admission만 중단하는 것으로 충분하지 않다.
3. 기존 예약의 stable incarnation을 기준으로 bounded capsule 복호화→새 tag 계산→비권위 shadow index를 저장한다. pending/FAILED control·retired 자료도 포함한다.
4. identity/namespace 유일성·전체 coverage·version·최신 control과 삭제 SLA/정비 시간 예산을 검증한다. 충돌/근거 부족은 중단하며 merge/삭제/새 incarnation으로 보정하지 않는다.
5. 모든 writer의 차단/epoch 검증을 확인한 뒤, 같은 권위 DB의 짧은 원자 경계에서 검증된 lookup profile/index 참조를 전환한다. 미완성 shadow는 정상 lookup에 사용하지 않는다.
6. old epoch process/cached profile이 재개되지 않도록 fence를 확인하고, 기존 작업 ref를 stable incarnation으로 재검증/재계획한 뒤 새 epoch writer만 재개한다.

단순 process 설정 배포·`.env` key 교체·dual-read만으로 유일성 보장을 선언하지 않는다. mixed epoch writer가 남으면 전환/재개할 수 없다.
정비 중에도 원 decision/30일/180일 clock은 멈추거나 연장되지 않는다. 삭제 SLA를 충족하지 못할 정비 시간/coverage라면 이 방식의 운영 gate가 미충족이며 온라인 프로토콜을 별도 설계해야 한다.
전환 commit UNKNOWN은 원 rotation identity/권위 profile을 재조회한다. 결과를 모른 채 옛 index로 되돌리거나 두 epoch를 동시에 권위로 쓰지 않는다.
old tag/키·shadow/backup cleanup은 유효 복구 자료와 삭제 정책을 확인한 뒤 실행한다. 종료 조건 없는 secret/원 key 영구 보존을 도입하지 않는다.

## root purge 뒤 control lookup

필수 header는 owner namespace 참조·slot incarnation·원 scope 종류/불변 ref·삭제 control/generation·policy/anchor revision·expiry 미정/확정의 구분·현재 CAS 식별에 한정한다.
parent Member/Book의 이름/Config/source 내용을 가져오지 않고 기존 control carrier로 판단한다. business FK/cascade가 header/control을 먼저 지우지 않게 물리 설계한다.
한 scope의 삭제가 키를 차단해도 namespace는 owner+operation 전역이다. 허용 target에 retired key는 기존 conflict, foreign/삭제 target은 기존 비노출/삭제 판정이 우선이다.
보호 key/capsule로 원 receipt를 replay하지 않는다. 복원은 [해제/복원 설계](restore-and-key-release.md)의 현재 control·epoch/키 가용성·quarantine을 따른다.

## profile 회전의 DB fence 후보

[SQL/잠금](sql-and-lock-plan.md)은 모든 receipt mutation의 namespace fence보다 먼저 권위 profile row를 FOR SHARE로 확인하는 기술 우선안이다.
정비 전환은 profile exclusive를 먼저 얻어 MAINTENANCE/epoch/version을 바꾸며 기존 writer를 drain한다. KEY SHARE로 비-key metadata 갱신까지 막았다고 하지 않는다.
cached epoch만으로 key를 조회/새로 생성하지 않는다. rotation backfill/activation은 명시 정비 권한·shadow coverage와 현재 profile에 결속한다.
[물리 후보](physical-model.md)의 epoch별 unique는 mixed epoch 유일성의 대용이 아니다. 실제 모든 writer/잠금 비용·키 custody/복원 수용은 미실행이다.
