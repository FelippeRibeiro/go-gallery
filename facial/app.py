"""Serviço local de reconhecimento facial.

POST /rostos  corpo = bytes da imagem
    200 {"rostos": [{"vetor": [128 floats], "largura": px, "altura": px}]}
    422 imagem ilegível
GET  /health

Não grava nada: recebe a imagem, devolve os vetores e descarta tudo. Não tem
autenticação, por isso só deve ser acessível pela rede interna do Docker.
"""

import json
import os
import signal
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import cv2
import numpy as np

MODELOS = os.environ.get("MODELOS", "/modelos")
MAX_BYTES = 12 << 20
MIN_ROSTO = 24  # px na foto original: menor que isso, o vetor não é confiável
CONFIANCA = 0.8
# O detector foi treinado para rostos de ~10 a 300 px. A escala grande acha os
# rostos pequenos de fotos de grupo; a pequena, os closes que enchem a foto.
ESCALAS = (1600, 480)

cv2.setNumThreads(int(os.environ.get("THREADS", "4")))
detector = cv2.FaceDetectorYN.create(f"{MODELOS}/yunet.onnx", "", (320, 320), CONFIANCA, 0.3, 5000)
reconhecedor = cv2.FaceRecognizerSF.create(f"{MODELOS}/sface.onnx", "")
trava = threading.Lock()  # os modelos não aceitam uso simultâneo


def detectar(img):
    """Rostos em coordenadas da imagem original, sem repetidos entre escalas."""
    alt, larg = img.shape[:2]
    achados = []
    fatores = {min(1.0, lado / max(alt, larg)) for lado in ESCALAS}
    for fator in sorted(fatores, reverse=True):
        menor = img
        if fator < 1:
            tam = (max(1, round(larg * fator)), max(1, round(alt * fator)))
            menor = cv2.resize(img, tam, interpolation=cv2.INTER_AREA)
        detector.setInputSize((menor.shape[1], menor.shape[0]))
        _, rostos = detector.detect(menor)
        if rostos is not None:
            for r in rostos:
                r = r.copy()
                r[:14] /= fator
                achados.append(r)
    if not achados:
        return []
    manter = cv2.dnn.NMSBoxes([r[:4].tolist() for r in achados], [float(r[14]) for r in achados], CONFIANCA, 0.3)
    return [achados[i] for i in np.array(manter).flatten() if min(achados[i][2:4]) >= MIN_ROSTO]


def extrair(dados):
    # IMREAD_COLOR aplica a rotação do EXIF.
    img = cv2.imdecode(np.frombuffer(dados, np.uint8), cv2.IMREAD_COLOR)
    if img is None:
        return None
    saida = []
    with trava:
        for r in detectar(img):
            v = reconhecedor.feature(reconhecedor.alignCrop(img, r)).flatten()
            norma = float(np.linalg.norm(v))
            if norma > 0:
                saida.append({"vetor": (v / norma).tolist(), "largura": float(r[2]), "altura": float(r[3])})
    return saida


class Servico(BaseHTTPRequestHandler):
    timeout = 60

    def responder(self, status, corpo):
        dados = json.dumps(corpo).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(dados)))
        self.end_headers()
        self.wfile.write(dados)

    def do_GET(self):
        self.responder(200 if self.path == "/health" else 404, {})

    def do_POST(self):
        if self.path != "/rostos":
            return self.responder(404, {})
        tamanho = self.headers.get("Content-Length", "")
        if not tamanho.isdigit() or not 0 < int(tamanho) <= MAX_BYTES:
            self.close_connection = True
            return self.responder(413, {"erro": "tamanho inválido"})
        try:
            rostos = extrair(self.rfile.read(int(tamanho)))
        except cv2.error as e:
            self.log_error("imagem recusada: %s", e)
            rostos = None
        if rostos is None:
            return self.responder(422, {"erro": "imagem ilegível"})
        self.responder(200, {"rostos": rostos})

    def log_request(self, *args):
        pass


if __name__ == "__main__":
    servidor = ThreadingHTTPServer(("", 8000), Servico)
    signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=servidor.shutdown).start())
    print("Reconhecimento facial na porta 8000", flush=True)
    servidor.serve_forever()
