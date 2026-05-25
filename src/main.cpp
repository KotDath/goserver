#include <QtQuick>
#include <auroraapp.h>
#include <QProcess>
#include <QProcessEnvironment>
#include <QDir>
#include <QQmlContext>
#include <QFile>
#include <QFileInfo>

int main(int argc, char *argv[])
{
    QScopedPointer<QGuiApplication> application(Aurora::Application::application(argc, argv));
    application->setOrganizationName(QStringLiteral("ru.kotdath"));
    application->setApplicationName(QStringLiteral("goserver"));

    QScopedPointer<QProcess> serverProcess(new QProcess());
    serverProcess->setProcessChannelMode(QProcess::MergedChannels);

    QStringList possiblePaths;
    possiblePaths << QStringLiteral("/usr/libexec/ru.kotdath.goserver/goserver-bin");
    possiblePaths << QDir(QCoreApplication::applicationDirPath()).absoluteFilePath(QStringLiteral("../libexec/ru.kotdath.goserver/goserver-bin"));

    QString serverPath;
    for (const QString &path : possiblePaths) {
        if (QFile::exists(path)) {
            serverPath = path;
            break;
        }
    }

    if (!serverPath.isEmpty()) {
        serverProcess->setProgram(serverPath);
        QProcessEnvironment env = QProcessEnvironment::systemEnvironment();
        const QString baseDir = QDir(QFileInfo(serverPath).absolutePath()).absoluteFilePath(QStringLiteral("../.."));
        env.insert(QStringLiteral("LLAMA_SERVER_PATH"),
                   QDir(baseDir).absoluteFilePath(QStringLiteral("libexec/ru.kotdath.goserver/llama-server")));
        env.insert(QStringLiteral("LOCAL_MODELS_DIR"),
                   QDir(baseDir).absoluteFilePath(QStringLiteral("share/ru.kotdath.goserver/models")));
        env.insert(QStringLiteral("LOCAL_LLM_LIBRARY_PATH"),
                   QDir(baseDir).absoluteFilePath(QStringLiteral("share/ru.kotdath.goserver/lib")));
        serverProcess->setProcessEnvironment(env);
        serverProcess->start();
        if (!serverProcess->waitForStarted(5000)) {
            qWarning() << "Failed to start Go server:" << serverProcess->errorString();
        }
    } else {
        qWarning() << "Go server binary not found, checked:" << possiblePaths;
    }

    QObject::connect(serverProcess.data(), &QProcess::readyReadStandardOutput, [&]() {
        QByteArray output = serverProcess->readAllStandardOutput();
        if (!output.isEmpty()) {
            qDebug() << "Go server:" << output.trimmed();
        }
    });

    QObject::connect(application.data(), &QCoreApplication::aboutToQuit, [&]() {
        if (serverProcess->state() != QProcess::NotRunning) {
            serverProcess->terminate();
            if (!serverProcess->waitForFinished(3000)) {
                serverProcess->kill();
            }
        }
    });

    QScopedPointer<QQuickView> view(Aurora::Application::createView());
    view->engine()->rootContext()->setContextProperty(QStringLiteral("serverUrl"), QStringLiteral("http://127.0.0.1:6543"));
    view->setSource(Aurora::Application::pathTo(QStringLiteral("qml/goserver.qml")));
    view->show();

    return application->exec();
}
