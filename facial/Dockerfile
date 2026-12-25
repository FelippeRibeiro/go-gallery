FROM python:3.13-slim
RUN pip install --no-cache-dir --root-user-action=ignore numpy==2.2.6 opencv-python-headless==4.12.0.88 && mkdir /modelos

# Modelos do OpenCV Zoo, fixados por commit e hash. Entram na imagem: depois do
# build nada é baixado. Licenças: YuNet MIT, SFace Apache 2.0.
ARG ZOO=https://media.githubusercontent.com/media/opencv/opencv_zoo/48b10fa505aeb51fbd127fc60a5c660040e823b7/models
ADD --chmod=644 --checksum=sha256:8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4 \
    ${ZOO}/face_detection_yunet/face_detection_yunet_2023mar.onnx /modelos/yunet.onnx
ADD --chmod=644 --checksum=sha256:0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79 \
    ${ZOO}/face_recognition_sface/face_recognition_sface_2021dec.onnx /modelos/sface.onnx

WORKDIR /app
COPY app.py .
RUN python -m py_compile app.py
USER 10001
EXPOSE 8000
CMD ["python", "-u", "app.py"]
